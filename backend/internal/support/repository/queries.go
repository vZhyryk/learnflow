package supportrepository

const (
	// A blocked or deleted user cannot read a reply.
	reachableUserSQL = `u.deleted_at IS NULL AND u.status NOT IN ('blocked', 'deleted')`

	// The "open" filter is the staff queue: it leaves out chats nobody can answer.
	chatFilterSQL = `
		WHERE ($1::text = '' OR c.status = $1) AND ($1::text <> 'open' OR (` + reachableUserSQL + `))`

	chatColumns = `id, user_id, status, created_at, updated_at, closed_at`

	// One statement, so two first messages of one user cannot create two chats.
	openChatForMessageSQL = `
		INSERT INTO support_chats (user_id) VALUES ($1)
		ON CONFLICT (user_id) WHERE status = 'open' DO UPDATE SET updated_at = now()
		RETURNING ` + chatColumns

	getChatSQL          = `SELECT ` + chatColumns + ` FROM support_chats WHERE id = $1`
	getChatForUpdateSQL = getChatSQL + ` FOR UPDATE`
	getOpenChatSQL      = `SELECT ` + chatColumns + ` FROM support_chats WHERE user_id = $1 AND status = 'open'`

	chatSummarySelectSQL = `
		SELECT c.id, c.user_id, c.status, c.created_at, c.updated_at, c.closed_at,
			COALESCE(NULLIF(p.first_name, ''), u.email)`
	chatSummaryFromSQL = `
		FROM support_chats c
		JOIN users u ON u.id = c.user_id
		LEFT JOIN user_profiles p ON p.user_id = u.id`

	listUserChatsSQL = chatSummarySelectSQL + `,
			(SELECT COUNT(*) FROM support_messages m WHERE m.chat_id = c.id AND m.read_at IS NULL AND m.sender_id <> c.user_id)` +
		chatSummaryFromSQL + `
		WHERE c.user_id = $1
		ORDER BY c.created_at DESC, c.id DESC
		LIMIT $2 OFFSET $3`
	countUserChatsSQL = `SELECT COUNT(*) FROM support_chats WHERE user_id = $1`

	listChatsSQL = chatSummarySelectSQL + `,
			(SELECT COUNT(*) FROM support_messages m WHERE m.chat_id = c.id AND m.read_at IS NULL AND m.sender_id = c.user_id)` +
		chatSummaryFromSQL + chatFilterSQL + `
		ORDER BY (c.status = 'open' AND ` + reachableUserSQL + `) DESC, c.updated_at DESC, c.id DESC
		LIMIT $2 OFFSET $3`
	getChatSummarySQL = chatSummarySelectSQL + `,
			(SELECT COUNT(*) FROM support_messages m WHERE m.chat_id = c.id AND m.read_at IS NULL AND m.sender_id = c.user_id)` +
		chatSummaryFromSQL + `
		WHERE c.id = $1`

	countChatsSQL = `SELECT COUNT(*) FROM support_chats c JOIN users u ON u.id = c.user_id` + chatFilterSQL

	touchChatSQL  = `UPDATE support_chats SET updated_at = now() WHERE id = $1`
	closeChatSQL  = `UPDATE support_chats SET status = 'closed', closed_at = now(), updated_at = now() WHERE id = $1 AND status = 'open'`
	reopenChatSQL = `UPDATE support_chats SET status = 'open', closed_at = NULL, updated_at = now() WHERE id = $1 AND status = 'closed'`

	messageSelectSQL = `
		SELECT m.id, m.chat_id, m.sender_id, m.sender_id <> c.user_id, m.body, m.read_at, m.created_at,
			m.reply_to_message_id, q.body, q.sender_id <> c.user_id`
	messageJoinSQL = `
		JOIN support_chats c ON c.id = m.chat_id
		LEFT JOIN support_messages q ON q.id = m.reply_to_message_id`

	// clock_timestamp, not now(): the chat row is already locked, so created_at follows commit order within a chat
	// and a catch-up read after a known message cannot skip one that committed later.
	createMessageSQL = `
		WITH inserted AS (
			INSERT INTO support_messages (chat_id, sender_id, body, reply_to_message_id, client_message_id, created_at)
			VALUES ($1, $2, $3, $4, $5, clock_timestamp())
			RETURNING *
		)` + messageSelectSQL + `
		FROM inserted m` + messageJoinSQL

	getMessageByClientIDSQL = messageSelectSQL + `
		FROM support_messages m` + messageJoinSQL + `
		WHERE m.sender_id = $1 AND m.client_message_id = $2`
	messageInChatSQL = `SELECT EXISTS (SELECT 1 FROM support_messages WHERE chat_id = $1 AND id = $2)`

	listMessagesSQL = messageSelectSQL + `
		FROM support_messages m` + messageJoinSQL + `
		WHERE m.chat_id = $1
		ORDER BY m.created_at DESC, m.id DESC
		LIMIT $2 OFFSET $3`
	countMessagesSQL = `SELECT COUNT(*) FROM support_messages WHERE chat_id = $1`

	listMessagesAfterSQL = messageSelectSQL + `
		FROM support_messages m` + messageJoinSQL + `
		WHERE m.chat_id = $1
			AND (m.created_at, m.id) > (SELECT a.created_at, a.id FROM support_messages a WHERE a.id = $2 AND a.chat_id = $1)
		ORDER BY m.created_at, m.id
		LIMIT $3`

	markReadSQL = `
		UPDATE support_messages m
		SET read_at = now()
		FROM support_chats c, support_messages up
		WHERE m.chat_id = $1 AND c.id = m.chat_id AND up.id = $2 AND up.chat_id = m.chat_id
			AND m.read_at IS NULL AND (m.sender_id = c.user_id) = $3
			AND (m.created_at, m.id) <= (up.created_at, up.id)`

	countUnreadSQL = `
		SELECT COUNT(*) FROM support_messages m
		JOIN support_chats c ON c.id = m.chat_id
		WHERE c.user_id = $1 AND m.sender_id <> c.user_id AND m.read_at IS NULL`

	notifyStaffSQL = `
		INSERT INTO notifications (user_id, kind, channel, title, body, delivery_status, payload_json, sent_at)
		SELECT u.id, 'support_message_admin', 'in_app', 'New support message', 'A user has written to support.', 'sent',
			jsonb_build_object('chat_id', $1::uuid, 'message_id', $2::uuid), now()
		FROM users u
		WHERE u.role IN ('admin', 'subadmin') AND u.status = 'active' AND u.deleted_at IS NULL
			AND NOT EXISTS (
				SELECT 1 FROM notifications n
				WHERE n.user_id = u.id AND n.channel = 'in_app' AND n.read_at IS NULL
					AND n.kind = 'support_message_admin' AND n.payload_json->>'chat_id' = ($1::uuid)::text
			)`

	notifyUserSQL = `
		INSERT INTO notifications (user_id, kind, channel, title, body, delivery_status, payload_json, sent_at)
		SELECT u.id, 'support_reply', 'in_app', 'Support replied', 'Support has answered in your chat.', 'sent',
			jsonb_build_object('chat_id', $1::uuid, 'message_id', $2::uuid), now()
		FROM support_chats c
		JOIN users u ON u.id = c.user_id
		WHERE c.id = $1::uuid AND u.status = 'active' AND u.deleted_at IS NULL
			AND NOT EXISTS (
				SELECT 1 FROM notifications n
				WHERE n.user_id = u.id AND n.channel = 'in_app' AND n.read_at IS NULL
					AND n.kind = 'support_reply' AND n.payload_json->>'chat_id' = ($1::uuid)::text
			)`

	// $2 is true for the staff: their notifications follow the user's messages, the user's follow the replies.
	markNotificationsReadSQL = `
		UPDATE notifications
		SET read_at = now()
		WHERE channel = 'in_app' AND read_at IS NULL
			AND kind = CASE WHEN $2::boolean THEN 'support_message_admin' ELSE 'support_reply' END
			AND payload_json->>'chat_id' = ($1::uuid)::text
			AND NOT EXISTS (
				SELECT 1 FROM support_messages m
				JOIN support_chats c ON c.id = m.chat_id
				WHERE m.chat_id = $1::uuid AND (m.sender_id = c.user_id) = $2::boolean AND m.read_at IS NULL
			)`
)
