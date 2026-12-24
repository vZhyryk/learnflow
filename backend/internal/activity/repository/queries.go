package activityrepository

const (
	insertActivitySQL = `
		INSERT INTO activity_log (user_id, event_type, resource_type, resource_id, metadata_json, created_at)
		VALUES ($1, $2, $3, $4, $5, clock_timestamp())
	`

	getUserActivitySQL = `
		SELECT id, user_id, event_type, resource_type, resource_id, metadata_json, created_at
		FROM activity_log
		WHERE user_id = $1
		ORDER BY created_at DESC, id DESC
		LIMIT $2 OFFSET $3
	`

	countUserActivitySQL = `
		SELECT COUNT(*) FROM activity_log WHERE user_id = $1
	`
)
