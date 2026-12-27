# Content Module

Architecture of `backend/internal/content`: the content item lifecycle and the public vs admin HTTP contract. The module mirrors
`backend/internal/courses` (see [courses_module.md](courses_module.md)): same layering (`transport/http` → `service` → `repository` → `domain`),
same lifecycle, same shared plumbing (`internal/shared/repository`, `internal/shared/validator`). Routes are wired in `backend/cmd/api/router/router.go`.

A content item has a `content_type` (`video` | `book` | `presentation`) that decides which media field is required to publish
(`video_url`, `body` or `file_url`), see `checkMediaReady` in `domain/models.go`.

## Content item lifecycle

```mermaid
stateDiagram-v2
    [*] --> draft: CreateContentItem
    draft --> published: PublishContentItem (ReadyToPublish() passes)
    published --> archived: ArchiveContentItem
    draft --> archived: ArchiveContentItem
    draft --> deleted: DeleteContentItem (soft)
    published --> deleted: DeleteContentItem (soft)
    archived --> deleted: DeleteContentItem (soft)
    deleted --> [*]
```

`PublishContentItem` works only from `draft` and only if `ContentItem.ReadyToPublish()` passes: non-empty `title`, `description`,
`thumbnail_url`, `seo_title`, `seo_description` and the media field for the `content_type`. Both checks run in the service transaction.
A publish sets `status`, `published_at` and `published_by_user_id` and writes an `admin_actions` row (`publish_item`) in the same
transaction; it emits no event.

`DeleteContentItem` is a soft delete (`deleted_at`), allowed from any status, and terminal.

## HTTP contract

Routes are registered in `transport/http/http.go`:

| Method + path | Chain | Handler | Service call |
|---|---|---|---|
| `GET /api/v1/content` | `Static` | `listContentItems` | `GetAllContentItems(ctx, PublishedStatus, params)` |
| `GET /api/v1/content/{slug}` | `Static` | `getContentItemBySlug` | `GetContentItemBySlug` |
| `GET /api/v1/admin/content` | admin | `listAllContentItems` | `GetAllContentItems(ctx, status, params)` (`?status=`, empty = all) |
| `POST /api/v1/admin/content` | admin | `createContentItem` | `CreateContentItem` (201 `{content_item_id}`) |
| `PUT /api/v1/admin/content` | admin | `updateContentItem` | `UpdateContentItem` (id in the JSON body) |
| `PUT /api/v1/admin/content/{id}/publish` | admin | `publishContentItem` | `PublishContentItem` |
| `PUT /api/v1/admin/content/{id}/archive` | admin | `archiveContentItem` | `ArchiveContentItem` |
| `DELETE /api/v1/admin/content/{id}` | admin | `deleteContentItem` | `DeleteContentItem` |

- **`Static`** is rate-limited and needs no authentication; the **admin chain** is `StaticWithAuth` plus `RequireRole(admin, subadmin)` (403 otherwise), the same chain instance courses uses.
- Public responses omit `body`, `video_url` and `file_url` (`WithoutPaidContent`): they are the paid part and need access.
- Lists are paginated. Admin "archived" and "all" lists include soft-deleted rows on purpose (`.claude/rules/db-conventions.md`).
- There is no admin get-by-id route: only the admin list and the public get-by-slug exist.
