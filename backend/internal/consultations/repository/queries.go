package consultationsrepository

const (
	publicSlotsColumns = `id, consultant_id, date, to_char(start_time, 'HH24:MI'), duration_minutes, status`
	slotsColumns       = `id, consultant_id, date, to_char(start_time, 'HH24:MI'), duration_minutes, status, updated_by, created_at, updated_at`
	briefColumns       = `id, user_id, slot_id, goal_type, goal, context, review_notes, created_at, updated_at`
	bookingColumns     = `id, brief_id, user_id, slot_id, payment_id, status, scheduled_at, confirmed_at, cancelled_at, completed_at, handled_by_user_id, notes, created_at, updated_at`

	// $3 is an optional consultant filter: NULL lists every consultant.
	// $4 is the earliest bookable wall-clock time of the schedule's time zone. Slots of a consultant who is blocked,
	// deleted or no longer an admin are not offered (the EXISTS filter in both queries).
	getAvailableSlotsSQL = `
		SELECT ` + publicSlotsColumns + `
		FROM consultation_slots
		WHERE status = 'available' AND date BETWEEN $1 AND $2 AND ($3::uuid IS NULL OR consultant_id = $3)
			AND date + start_time >= $4::timestamp
			AND EXISTS (SELECT 1 FROM users u WHERE u.id = consultant_id AND u.role = 'admin' AND u.status = 'active' AND u.deleted_at IS NULL)
		ORDER BY date, start_time, consultant_id
	`

	countAvailableSlotsSQL = `
		SELECT COUNT(*)
		FROM consultation_slots
		WHERE status = 'available' AND date BETWEEN $1 AND $2 AND ($3::uuid IS NULL OR consultant_id = $3)
			AND date + start_time >= $4::timestamp
			AND EXISTS (SELECT 1 FROM users u WHERE u.id = consultant_id AND u.role = 'admin' AND u.status = 'active' AND u.deleted_at IS NULL)
	`

	// The join condition matches idx_consultation_bookings_slot_id_active_unique, so a slot has at most
	// one live booking and is never listed twice.
	getAllSlotsSQL = `
		SELECT s.id, s.consultant_id, s.date, to_char(s.start_time, 'HH24:MI'), s.duration_minutes, s.status,
			s.updated_by, s.created_at, s.updated_at, b.brief_id, b.user_id
		FROM consultation_slots s
		LEFT JOIN consultation_bookings b
			ON b.slot_id = s.id AND b.status IN ('created', 'confirmed')
		WHERE s.date BETWEEN $1 AND $2 AND ($3::uuid IS NULL OR s.consultant_id = $3)
		ORDER BY s.date, s.start_time, s.consultant_id
	`

	countAllSlotsSQL = `
		SELECT COUNT(*)
		FROM consultation_slots
		WHERE date BETWEEN $1 AND $2 AND ($3::uuid IS NULL OR consultant_id = $3)
	`

	// ORDER BY id keeps the lock order stable between concurrent bulk updates.
	getSlotsByIDsForUpdateSQL = `
		SELECT ` + slotsColumns + `
		FROM consultation_slots
		WHERE id = ANY($1::uuid[])
		ORDER BY id
		FOR UPDATE
	`

	// A booked slot is never changed here, even if the caller forgot to filter it out.
	updateSlotsStatusSQL = `
		UPDATE consultation_slots
		SET status = $1, updated_by = $2, updated_at = now()
		WHERE id = ANY($3::uuid[]) AND status <> 'booked'
	`

	// Slots are unique per consultant, date and start time, so a repeated run only adds what is missing.
	createSlotsIfMissingSQL = `
		INSERT INTO consultation_slots (consultant_id, date, start_time, duration_minutes)
		SELECT $1, s.d, s.t, $4
		FROM unnest($2::date[], $3::time[]) AS s(d, t)
		ON CONFLICT (consultant_id, date, start_time) DO NOTHING
	`

	getSlotByIDSQL = `
		SELECT ` + slotsColumns + `
		FROM consultation_slots
		WHERE id = $1
	`

	// The profile is optional, so its fields fall back to empty strings.
	getConsultantsSQL = `
		SELECT u.id, COALESCE(up.first_name, ''), COALESCE(up.last_name, ''), COALESCE(up.avatar_url, ''), COALESCE(up.bio, '')
		FROM users u
		LEFT JOIN user_profiles up ON up.user_id = u.id
		WHERE u.role = 'admin' AND u.status = 'active' AND u.deleted_at IS NULL
		ORDER BY u.id
	`

	getUserByIDSQL = `
		SELECT u.id, COALESCE(up.first_name, ''), COALESCE(up.last_name, ''), COALESCE(up.avatar_url, ''), COALESCE(up.bio, ''), u.email,
			u.status = 'active' AND u.deleted_at IS NULL, u.role = 'admin'
		FROM users u
		LEFT JOIN user_profiles up ON up.user_id = u.id
		WHERE u.id = $1
	`

	lockUserBookingsSQL = `
		SELECT pg_advisory_xact_lock(hashtextextended('booking:' || $1::text, 0))
	`

	countUpcomingBookingsSQL = `
		SELECT COUNT(*)
		FROM consultation_bookings
		WHERE user_id = $1 AND status IN ('created', 'confirmed') AND scheduled_at > now()
	`

	insertBriefSQL = `
		INSERT INTO consultation_briefs (user_id, slot_id, goal_type, goal, context)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING ` + briefColumns

	getBriefByIDSQL = `
		SELECT ` + briefColumns + `
		FROM consultation_briefs
		WHERE id = $1
		FOR UPDATE
	`

	updateContextBriefSQL = `
		UPDATE consultation_briefs
		SET goal_type = $3,
		goal = $4,
		context = $5,
		updated_at = now()
		WHERE id = $1 AND user_id = $2
	`

	updateSlotBriefSQL = `
		UPDATE consultation_briefs
		SET slot_id = $3,
		updated_at = now()
		WHERE id = $1 AND user_id = $2
	`

	addNotesToBriefSQL = `
		UPDATE consultation_briefs
		SET review_notes = $2,
		updated_at = now()
		WHERE id = $1 AND slot_id IN (SELECT id FROM consultation_slots WHERE consultant_id = $3)
	`

	insertBookingSQL = `
		INSERT INTO consultation_bookings (brief_id, user_id, slot_id, scheduled_at)
		VALUES ($1, $2, $3, $4)
		RETURNING ` + bookingColumns

	updateBookingSlotSQL = `
		UPDATE consultation_bookings
		SET status = 'created',
		slot_id = $2,
		scheduled_at = $3,
		confirmed_at = NULL,
		handled_by_user_id = NULL,
		updated_at = now()
		WHERE id = $1 AND status <> 'cancelled' AND status <> 'completed' AND status <> 'no_show'
	`

	confirmBookingSQL = `
		UPDATE consultation_bookings
		SET status = 'confirmed',
		confirmed_at = now(),
		handled_by_user_id = $2,
		updated_at = now()
		WHERE id = $1 AND status = 'created' AND scheduled_at > now()
	`

	cancelBookingSQL = `
		UPDATE consultation_bookings
		SET status = 'cancelled',
		cancelled_at = now(),
		updated_at = now()
		WHERE id = $1 AND status IN ('created', 'confirmed')
	`

	getUpcomingBookingsOfUserSQL = `
		SELECT ` + bookingColumns + `
		FROM consultation_bookings
		WHERE status IN ('created', 'confirmed') AND scheduled_at > now()
		AND (user_id = $1 OR slot_id IN (SELECT id FROM consultation_slots WHERE consultant_id = $1))
		ORDER BY id
		FOR UPDATE
	`

	getUnconfirmedBookingsSQL = `
		SELECT ` + bookingColumns + `
		FROM consultation_bookings
		WHERE status = 'created' AND scheduled_at > now() AND updated_at < $1
		ORDER BY id
		LIMIT 100
		FOR UPDATE SKIP LOCKED
	`

	cancelBookingByUserSQL = `
		UPDATE consultation_bookings
		SET status = 'cancelled',
		cancelled_at = now(),
		updated_at = now()
		WHERE id = $1 AND user_id = $2 AND status IN ('created', 'confirmed')
	`

	cancelBookingByAdminSQL = `
      UPDATE consultation_bookings
      SET status = 'cancelled',
          cancelled_at = now(),
          handled_by_user_id = $2,
          updated_at = now()
      WHERE id = $1
        AND status IN ('created', 'confirmed') AND scheduled_at > now()
        AND (status = 'created' OR handled_by_user_id = $2)
        AND slot_id IN (SELECT id FROM consultation_slots WHERE consultant_id = $2)`

	finishBookingSQL = `
		UPDATE consultation_bookings
		SET status = $3,
		completed_at = now(),
		updated_at = now()
		WHERE id = $1 AND handled_by_user_id = $2 AND status = 'confirmed'
	`

	getUserBookingsSQL = `
		SELECT
			cb.id,
			cb.status,
			cb.scheduled_at,
			cb.confirmed_at,
			cb.created_at,
			cbr.goal_type,
			cbr.goal,
			cbr.context,
			cs.date,
			to_char(cs.start_time, 'HH24:MI'),
			cs.duration_minutes,
			COALESCE(up.first_name, ''),
			COALESCE(up.last_name, ''),
			COALESCE(up.avatar_url, ''),
			COALESCE(CASE WHEN cb.status = 'confirmed' THEN up.phone_number END, ''),
			COALESCE(u.email, '')
		FROM consultation_bookings cb
		JOIN consultation_briefs cbr ON cbr.id = cb.brief_id
		JOIN consultation_slots cs ON cs.id = cb.slot_id
		LEFT JOIN users u ON u.id = cs.consultant_id AND u.deleted_at IS NULL
		LEFT JOIN user_profiles up ON up.user_id = u.id
		WHERE cb.user_id = $1
		ORDER BY cs.date DESC, cs.start_time DESC, cb.id
		LIMIT $2 OFFSET $3
	`

	countUserBookingsSQL = `
		SELECT COUNT(*)
		FROM consultation_bookings
		WHERE user_id = $1
	`

	adminBookingFilterSQL = `
		WHERE ($1::uuid IS NULL OR cs.consultant_id = $1)
          	AND ($2::boolean IS NULL OR (cb.confirmed_at IS NOT NULL) = $2)
          	AND ($3::boolean IS NULL OR (cb.cancelled_at IS NOT NULL) = $3)
          	AND ($4::boolean IS NULL OR (cb.status = 'completed') = $4)
	`

	getAdminBookingsSQL = `
		SELECT
			cb.id,
			cb.status,
			cb.scheduled_at,
			cb.confirmed_at,
			cb.created_at,
			cbr.goal_type,
			cbr.goal,
			cbr.context,
			cs.date,
			to_char(cs.start_time, 'HH24:MI'),
			cs.duration_minutes,
			COALESCE(cb.notes, '') as booking_notes,
			COALESCE(cbr.review_notes, ''),
			COALESCE(up.first_name, '') as user_first_name,
			COALESCE(up.last_name, '') as user_last_name,
			up.date_of_birth as user_birth_date,
			COALESCE(up.avatar_url, '') as user_avatar_url,
			COALESCE(up.phone_number, '') as user_phone_number,
			COALESCE(u.email, '') as user_email
		FROM consultation_bookings cb
		JOIN consultation_briefs cbr ON cbr.id = cb.brief_id
		JOIN consultation_slots cs ON cs.id = cb.slot_id
		LEFT JOIN users u ON u.id = cb.user_id AND u.deleted_at IS NULL
		LEFT JOIN user_profiles up ON up.user_id = u.id
		` + adminBookingFilterSQL + `
		ORDER BY cs.date DESC, cs.start_time DESC, cb.id
		LIMIT $5 OFFSET $6`

	countAdminBookingsSQL = `
		SELECT COUNT(*)
		FROM consultation_bookings cb
		JOIN consultation_slots cs ON cs.id = cb.slot_id
		` + adminBookingFilterSQL

	getBookingByIDByUserSQL = `
		SELECT ` + bookingColumns + `
		FROM consultation_bookings
		WHERE id = $1 AND user_id = $2
		FOR UPDATE
		`
	getBookingByIDByAdminSQL = `
		SELECT ` + bookingColumns + `
		FROM consultation_bookings
		WHERE id = $1 AND slot_id IN (SELECT id FROM consultation_slots WHERE consultant_id = $2)
		FOR UPDATE
		`

	getBookingByBriefIDSQL = `
		SELECT ` + bookingColumns + `
		FROM consultation_bookings
		WHERE brief_id = $1
		FOR UPDATE
		`

	freeSlotSQL = `
		UPDATE consultation_slots
		SET status = 'available',
		updated_at = now(),
		updated_by = $2
		WHERE id = $1 AND status = 'booked'
		RETURNING ` + slotsColumns

	scheduleBookSlotSQL = `
		UPDATE consultation_slots
		SET status = 'booked',
		updated_at = now(),
		updated_by = $2
		WHERE id = $1 AND status = 'available'
	`

	addNotesToBookingSQL = `
		UPDATE consultation_bookings
		SET notes = $2,
		updated_at = now()
		WHERE id = $1
	`

	deletePendingRemindersSQL = `
		DELETE FROM booking_reminders
		WHERE booking_id = $1 AND status = 'pending'
	`

	insertRemindersSQL = `
		INSERT INTO booking_reminders (booking_id, recipient_id, recipient_role, hours_before, remind_at, send_until)
		SELECT $1, r.recipient_id, r.role, p.hours_before, p.remind_at, p.send_until
		FROM unnest($2::uuid[], $3::text[]) AS r(recipient_id, role)
		CROSS JOIN unnest($4::int[], $5::timestamptz[], $6::timestamptz[]) AS p(hours_before, remind_at, send_until)
		ON CONFLICT ON CONSTRAINT booking_reminders_unique_reminder DO NOTHING
	`
)
