package notificationsrepository

const (
	getUserNotificationsSQL = `
		SELECT id, kind, title, body, payload_json, read_at, created_at
		FROM notifications
		WHERE user_id = $1 AND channel = 'in_app' AND (NOT $2::boolean OR read_at IS NULL)
		ORDER BY created_at DESC, id DESC
		LIMIT $3 OFFSET $4
	`

	countUserNotificationsSQL = `
		SELECT COUNT(*) FROM notifications WHERE user_id = $1 AND channel = 'in_app' AND (NOT $2::boolean OR read_at IS NULL)
	`

	countUnreadSQL = `
		SELECT COUNT(*) FROM notifications WHERE user_id = $1 AND channel = 'in_app' AND read_at IS NULL
	`

	markReadSQL = `
		UPDATE notifications
		SET read_at = COALESCE(read_at, now())
		WHERE id = $1 AND user_id = $2 AND channel = 'in_app'
	`

	markAllReadSQL = `
		UPDATE notifications
		SET read_at = now()
		WHERE user_id = $1 AND channel = 'in_app' AND read_at IS NULL
	`
)
