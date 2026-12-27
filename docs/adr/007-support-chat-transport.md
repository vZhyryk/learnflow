# ADR-007: Support Chat — Transport, Authentication and Chat Model

**Status:** Accepted — partly implemented (Phase 4.1). Not built yet: delivery between replicas (Redis Pub/Sub), the unread email, metrics.

## Context

Users and admins exchange support messages in real time. A browser `WebSocket` cannot send an `Authorization` header, an open connection receives data without sending any request, and several API replicas each hold only their own connections.

## Decision

**Chat model.** Each request is its own `support_chats` row; a user has at most one open chat. The UI shows one window with closed requests collapsed. A message sent with no open chat creates a new one. The user can reopen a closed chat within 30 days (`SUPPORT_REOPEN_WINDOW`), an admin or subadmin at any time; both only when the user has no other open chat.

**Replies.** A message may quote another message of the same chat (`reply_to_message_id`, enforced by a composite foreign key).

**Authentication.** The same JWT as the REST API, checked by a WebSocket middleware, never passed in the query string:

- the first message is `auth`; without it the connection is closed after 5 s
- every client message carries the token and is checked like `AuthenticateUser` does
- every 30 s the server checks the connection even when the client is silent (expiry, blocklist, role)
- after a token refresh the client sends `auth` with the new token
- a failed check closes the connection with an "unauthorized" code and the frontend logs out

**Closing.** Only an admin or subadmin closes a chat, by hand (`PUT /api/v1/admin/support/chats/{id}/status`); there is no auto-close and no worker for it. A closed chat takes no messages: staff get an error, the user's next message opens a new chat. The 30 days count from closing and limit only the user's reopen, so that one request stays about one problem.

**Endpoints.** `GET /api/v1/support/ws` for users, `GET /api/v1/admin/support/ws` for admins and subadmins (role and its revocation are checked like the token). REST covers history, lists, unread count, closing and reopening; messages are sent only over WebSocket. `Origin` must be the API's own host or listed in `CORS_TRUSTED_ORIGINS`.

**Protocol.** One JSON object per frame; `token` is required in every client message, `request_id` is optional and echoed in the reply.

| Client `type` | `data` | Reply |
| --- | --- | --- |
| `auth` | — | none; must be first, later ones only replace the token |
| `message` | `body`, `reply_to_message_id`, `chat_id` (staff only; a user's message goes to their open chat) | `message` with the stored message |
| `read` | `chat_id`, `up_to` (both sides; a chat that is not the user's looks missing) | `read` with `chat_id`, `up_to`, `count` |

The server also sends events without `request_id`: `message` (the stored message), `read` (`chat_id`, `up_to`, `count`, only when something changed) and `status` (`chat_id`, `status`, after a close or reopen). They go to the chat owner's user sockets and to every staff socket, except the connection that sent the command: it gets the reply instead. The client drops duplicates by `id`.

A failed command answers `{"type":"error","error":"..."}` and keeps the connection; unexpected errors show as `internal error`. The first message must be `auth`: a command sent first would only be read for its token and silently lost.

**Limits**, per API replica:

| Limit | Value | Why |
| --- | --- | --- |
| Message body | 4000 characters | no CHECK in the database |
| Frame | 32 KB | fits the longest body with the token |
| `message` per user | 10 in 10 s | each one writes a row and a notification per admin |
| Commands per user | 30 in 10 s | `read` is a database update; repeated `auth` is not counted |
| Connections per user | 5 | |
| First `auth` | within 5 s | silent connections would hold resources without a token |
| Send queue | 16 messages per connection | a client that falls behind is disconnected instead of delaying the others, and catches up over REST |
| Ping | every 30 s, pong within 10 s | drops dead connections; the browser answers by itself |

**Close codes and the client.** The server never reconnects; the frontend does.

| Code | Meaning | Frontend |
| --- | --- | --- |
| 1008 `unauthorized` | token invalid, expired, blocked, other user or role | log out |
| 1008 `auth expected`, 1003, 1009 | frontend bug | do not retry in a loop |
| 1013 | Redis unavailable or too many connections | reconnect with a delay |
| 1001, 1006, 1011 | shutdown of this replica, network loss, server error | reconnect with a delay |
| 1000 | closed on purpose | nothing |

Reconnect with a growing delay (1 s up to 30 s, with jitter); refresh the access token first if it has expired; send `auth`; fetch what was missed with `?after=`.

**Code layout.** One connection per client. `internal/infrastructure/ws` owns it: authentication, `Session.Read` returning only verified commands, a 30 s token recheck and ping, each in its own goroutine with its own `recover`. `internal/infrastructure/ws` also holds the hub (which connections this process has) and a queue with its own writer per connection. `internal/support/transport/ws` runs the chat commands, broadcasts the service's events through the hub and knows nothing about tokens. The service broadcasts only after commit, through `supportdomain.Broadcaster` (not `events.Publisher`, which is the task queue); Redis Pub/Sub will replace that implementation.

**Delivery between replicas (planned).** Messages are written to PostgreSQL first and published to Redis Pub/Sub after commit; each API process has a hub for its own connections.

**Missed messages.** After reconnecting, the client fetches everything after the last message it has (`?after=<message_id>`) from the database over REST and drops duplicates by `id`.

**Read state.** While the chat window is visible the client sends `{"type":"read","data":{"chat_id":"<chat_id>","up_to":"<message_id>"}}` with its token over the WebSocket. The server sets `support_messages.read_at` on the other side's messages up to that one and tells the other side. `read_at` is shared by all admins: a message read by one is read for all.

## Consequences

- A blocked or demoted user can receive messages for up to 30 s
- Pub/Sub does not store messages, so the database is the source of truth
- No unread count per admin; that would need a read position per participant
- Needs `support_chats.closed_at` for the reopen window
- No new infrastructure; `github.com/coder/websocket` is a new dependency
