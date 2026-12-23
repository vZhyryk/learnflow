package progressrepository

const (
	contentExistsSQL = `
		SELECT EXISTS (
			SELECT 1 FROM content_items WHERE id = $1 AND status = 'published' AND deleted_at IS NULL
		)
	`

	// Timestamps written by the progress statements use clock_timestamp(), not now(): now() is the start of the transaction, which can
	// precede the created_at of a row another transaction just stored, and the *_after_created checks would reject it.

	// lockUserProgressSQL takes a transaction-scoped lock on the user, so two completions of one user never count against a stale state.
	lockUserProgressSQL = `
		SELECT pg_advisory_xact_lock(hashtextextended('progress:' || $1::text, 0))
	`

	completeContentSQL = `
		WITH prev AS (
			SELECT status FROM user_content_progress WHERE user_id = $1 AND content_item_id = $2
		)
		INSERT INTO user_content_progress (user_id, content_item_id, status, progress_percent, started_at, last_interacted_at, completed_at)
		VALUES ($1, $2, 'completed', 100, clock_timestamp(), clock_timestamp(), clock_timestamp())
		ON CONFLICT ON CONSTRAINT user_content_progress_unique DO UPDATE SET
			status = 'completed',
			progress_percent = 100,
			started_at = COALESCE(user_content_progress.started_at, clock_timestamp()),
			last_interacted_at = clock_timestamp(),
			completed_at = COALESCE(user_content_progress.completed_at, clock_timestamp()),
			updated_at = clock_timestamp()
		RETURNING completed_at, COALESCE((SELECT status FROM prev), '') = 'completed'
	`

	// recalculateCoursesSQL counts, for every accessible course holding the item, the completed required published items,
	// stores the percent and status, and reports whether a course has just become completed.
	recalculateCoursesSQL = `
		WITH affected AS (
			SELECT DISTINCT cci.course_id
			FROM course_content_items cci
			JOIN courses c ON c.id = cci.course_id AND c.deleted_at IS NULL
			JOIN user_course_access uca ON uca.course_id = cci.course_id AND uca.user_id = $1
				AND uca.status = 'active' AND (uca.expires_at IS NULL OR uca.expires_at > now())
			WHERE cci.content_item_id = $2
		), stats AS (
			SELECT a.course_id,
				count(*) FILTER (WHERE cci.is_required) AS total,
				count(*) FILTER (WHERE cci.is_required AND ucp.status = 'completed') AS done
			FROM affected a
			JOIN course_content_items cci ON cci.course_id = a.course_id
			JOIN content_items ci ON ci.id = cci.content_item_id AND ci.status = 'published' AND ci.deleted_at IS NULL
			LEFT JOIN user_content_progress ucp ON ucp.user_id = $1 AND ucp.content_item_id = cci.content_item_id
			GROUP BY a.course_id
		), calc AS (
			SELECT course_id,
				CASE WHEN total = 0 THEN 0 ELSE done * 100 / total END AS percent,
				CASE WHEN total = 0 THEN 'not_started' WHEN done = total THEN 'completed' ELSE 'in_progress' END AS status
			FROM stats
		), prev AS (
			SELECT course_id, status FROM user_course_progress
			WHERE user_id = $1 AND course_id IN (SELECT course_id FROM calc)
		)
		INSERT INTO user_course_progress (user_id, course_id, status, progress_percent, started_at, last_interacted_at, completed_at)
		SELECT $1::uuid, course_id, status, percent,
			CASE WHEN status = 'not_started' THEN NULL ELSE clock_timestamp() END,
			clock_timestamp(),
			CASE WHEN status = 'completed' THEN clock_timestamp() END
		FROM calc
		ON CONFLICT ON CONSTRAINT user_course_progress_unique DO UPDATE SET
			status = EXCLUDED.status,
			progress_percent = EXCLUDED.progress_percent,
			started_at = COALESCE(user_course_progress.started_at, EXCLUDED.started_at),
			last_interacted_at = clock_timestamp(),
			completed_at = CASE WHEN EXCLUDED.status = 'completed' THEN COALESCE(user_course_progress.completed_at, clock_timestamp()) END,
			updated_at = clock_timestamp()
		RETURNING user_course_progress.course_id,
			(SELECT slug FROM courses WHERE id = user_course_progress.course_id),
			user_course_progress.progress_percent,
			user_course_progress.status,
			user_course_progress.status = 'completed'
				AND COALESCE((SELECT p.status FROM prev p WHERE p.course_id = user_course_progress.course_id), '') <> 'completed'
	`

	listUserCoursesSQL = `
		SELECT c.id, c.slug, c.title, c.thumbnail_url,
			COALESCE(p.progress_percent, 0), COALESCE(p.status, 'not_started'), p.last_interacted_at, uca.expires_at
		FROM user_course_access uca
		JOIN courses c ON c.id = uca.course_id AND c.deleted_at IS NULL
		LEFT JOIN user_course_progress p ON p.user_id = uca.user_id AND p.course_id = c.id
		WHERE uca.user_id = $1 AND uca.status = 'active' AND (uca.expires_at IS NULL OR uca.expires_at > now())
		ORDER BY p.last_interacted_at DESC NULLS LAST, c.title, c.id
		LIMIT $2 OFFSET $3
	`

	countUserCoursesSQL = `
		SELECT COUNT(*)
		FROM user_course_access uca
		JOIN courses c ON c.id = uca.course_id AND c.deleted_at IS NULL
		WHERE uca.user_id = $1 AND uca.status = 'active' AND (uca.expires_at IS NULL OR uca.expires_at > now())
	`

	getUserCourseSQL = `
		SELECT c.id, c.slug, c.title, c.thumbnail_url,
			COALESCE(p.progress_percent, 0), COALESCE(p.status, 'not_started'), p.last_interacted_at, uca.expires_at
		FROM user_course_access uca
		JOIN courses c ON c.id = uca.course_id AND c.deleted_at IS NULL
		LEFT JOIN user_course_progress p ON p.user_id = uca.user_id AND p.course_id = c.id
		WHERE uca.user_id = $1 AND c.slug = $2 AND uca.status = 'active' AND (uca.expires_at IS NULL OR uca.expires_at > now())
	`

	getCourseItemsSQL = `
		SELECT cci.course_id, ci.id, ci.title, cci.position, cci.is_required,
			COALESCE(ucp.status, 'not_started'), ucp.completed_at
		FROM course_content_items cci
		JOIN content_items ci ON ci.id = cci.content_item_id AND ci.status = 'published' AND ci.deleted_at IS NULL
		LEFT JOIN user_content_progress ucp ON ucp.user_id = $1 AND ucp.content_item_id = ci.id
		WHERE cci.course_id = ANY($2::uuid[])
		ORDER BY cci.course_id, cci.position
	`

	userExistsSQL = `
		SELECT EXISTS (SELECT 1 FROM users WHERE id = $1 AND deleted_at IS NULL)
	`
)
