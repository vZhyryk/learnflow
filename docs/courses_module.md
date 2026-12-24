# Courses Module

Architecture of `backend/internal/courses`: the course lifecycle and the public vs admin HTTP contract.
Layering: `transport/http` → `service` → `repository` → `domain`. Routes are wired in `backend/cmd/api/router/router.go`.

## Course lifecycle

```mermaid
stateDiagram-v2
    [*] --> draft: CreateCourse
    draft --> published: PublishCourse (ReadyToPublish() passes)
    published --> archived: ArchiveCourse
    draft --> archived: ArchiveCourse
    draft --> deleted: DeleteCourse (soft)
    published --> deleted: DeleteCourse (soft)
    archived --> deleted: DeleteCourse (soft)
    deleted --> [*]
```

`PublishCourse` works only from `draft` (any other status gives `ErrInvalidCourseStatus`, 422) and only if `Course.ReadyToPublish()`
passes: non-empty `title` and `description`, at least one of `thumbnail_url` / `preview_video_url`, `seo_title` and `seo_description`.
Both checks run inside the service transaction before the repository update.

`publishCourseSQL` sets `status`, `published_at` and `published_by_user_id` for a row with `deleted_at IS NULL`; the DB constraint
`courses_published_requires_published_at` forbids `published` without `published_at`. A publish writes an `admin_actions` audit row
(`publish_item`) in the same transaction; it emits no event.

`DeleteCourse` is a soft delete (`deleted_at`), allowed from any status, and terminal: nothing un-deletes a course.

## HTTP contract

Routes are registered in `transport/http/http.go`:

| Method + path | Chain | Handler | Service call |
|---|---|---|---|
| `GET /api/v1/courses` | `Static` | `listCourses` | `GetAllCourses(ctx, PublishedStatus, params)` |
| `GET /api/v1/courses/{slug}` | `Static` | `getCourseBySlug` | `GetCourseBySlug` |
| `GET /api/v1/admin/courses` | admin | `listAllCourses` | `GetAllCourses(ctx, status, params)` (`?status=draft\|published\|archived`, empty = all) |
| `POST /api/v1/admin/courses` | admin | `createCourse` | `CreateCourse` (201 `{course_id}`) |
| `PUT /api/v1/admin/courses` | admin | `updateCourse` | `UpdateCourse` (course id is in the JSON body, not the path) |
| `PUT /api/v1/admin/courses/{id}/publish` | admin | `publishCourse` | `PublishCourse` |
| `PUT /api/v1/admin/courses/{id}/archive` | admin | `archiveCourse` | `ArchiveCourse` |
| `DELETE /api/v1/admin/courses/{id}` | admin | `deleteCourse` | `DeleteCourse` |

- **`Static`** (`chains.Static`) is rate-limited and needs no authentication, so the public routes are anonymous.
- **admin chain** is `chains.StaticWithAuth` plus `RequireRole(admin, subadmin)`; any other role gets 403.
- All list endpoints are paginated (`pagination.ParsePaginationParams`, `LIMIT $1 OFFSET $2`) and return `{"courses": [...], "total": n}`.
- Admin "archived" and "all" lists deliberately include soft-deleted rows (`getAllArchivedCoursesSQL`, `getAllCoursesSQL`), see `.claude/rules/db-conventions.md`.

Error mapping (`transport/http/errors.go`): not found → 404, validation errors (including an invalid `?status=` and an invalid course status) → 422, anything else → 500.
