package usersrepository

const (
	getProfileByUserIDSQL = `
		SELECT
			user_id,
			first_name,
			last_name,
			phone_number,
			country,
			city,
			date_of_birth,
			gender,
			ui_language,
			avatar_url,
			timezone,
			bio,
			created_at,
			updated_at
		FROM user_profiles
		WHERE user_id = $1
  `

	updateProfileSQL = `
		UPDATE user_profiles
		SET
			first_name = $2,
			last_name = $3,
			phone_number = $4,
			country = $5,
			city = $6,
			date_of_birth = $7,
			gender = $8,
			ui_language = $9,
			avatar_url = $10,
			timezone = $11,
			bio = $12,
			updated_at = now()
		WHERE user_id = $1
  `

	getNotificationPreferencesSQL = `
		SELECT email_on_announcement, email_on_support_reply, email_on_support_message
		FROM notification_preferences
		WHERE user_id = $1
  `

	upsertNotificationPreferencesSQL = `
		INSERT INTO notification_preferences (user_id, email_on_announcement, email_on_support_reply, email_on_support_message)
		VALUES ($1, COALESCE($2::boolean, true), COALESCE($3::boolean, true), COALESCE($4::boolean, true))
		ON CONFLICT (user_id) DO UPDATE SET
			email_on_announcement = COALESCE($2::boolean, notification_preferences.email_on_announcement),
			email_on_support_reply = COALESCE($3::boolean, notification_preferences.email_on_support_reply),
			email_on_support_message = COALESCE($4::boolean, notification_preferences.email_on_support_message),
			updated_at = now()
		RETURNING email_on_announcement, email_on_support_reply, email_on_support_message
  `
)
