package progressdomain

import (
	"context"
	"encoding/json"

	"learnflow_backend/internal/shared/pagination"
)

// Transactor executes a function within a database transaction.
type Transactor interface {
	InTransaction(ctx context.Context, fn func(ctx context.Context) error) error
}

// ContentChecker reports whether a content item is published and not deleted; the content repository implements it.
type ContentChecker interface {
	CheckIfContentItemExistsActiveByID(ctx context.Context, contentItemID string) (bool, error)
}

// AccessChecker checks whether a user has access to a content item.
type AccessChecker interface {
	HasAccessContent(ctx context.Context, userID, contentID string) (bool, error)
}

// ActivityRecorder writes a user's action to the activity log; it joins the transaction carried by ctx.
type ActivityRecorder interface {
	InsertLog(ctx context.Context, userID *string, eventType, resourceType, resourceID string, metadata json.RawMessage) error
}

// Repository persists and reads the content and course progress of users.
type Repository interface {
	// LockUserProgress serializes the progress writes of one user until the transaction ends.
	LockUserProgress(ctx context.Context, userID string) error
	// CompleteContent marks the item completed; completing it again keeps the first completion time.
	CompleteContent(ctx context.Context, userID, contentID string) (CompletedContent, error)
	// RecalculateCoursesByContent recomputes the progress of every course the user can access that contains the item.
	RecalculateCoursesByContent(ctx context.Context, userID, contentID string) ([]CourseChange, error)
	// RecalculateCourseByID stores the progress of one accessible course only when all its required items are completed.
	RecalculateCourseByID(ctx context.Context, userID, courseID string) ([]CourseChange, error)
	// ListUserCourses returns the courses the user has active access to and their total count.
	ListUserCourses(ctx context.Context, userID string, params pagination.Params) ([]*CourseProgress, int, error)
	// GetUserCourse returns one accessible course with its items, or ErrCourseNotFound.
	GetUserCourse(ctx context.Context, userID, slug string) (*CourseDetail, error)
	// GetCourseItems returns the items of the courses with the user's state, keyed by course id.
	GetCourseItems(ctx context.Context, userID string, courseIDs []string) (map[string][]ItemProgress, error)
	// UserExists reports whether the user exists and is not deleted.
	UserExists(ctx context.Context, userID string) (bool, error)
}

// Service is the progress use-case layer.
type Service interface {
	CompleteContent(ctx context.Context, userID, contentID string) (*CompleteResult, error)
	ListMyCourses(ctx context.Context, userID string, params pagination.Params) ([]*CourseProgress, int, error)
	GetMyCourse(ctx context.Context, userID, slug string) (*CourseDetail, error)
	GetUserProgress(ctx context.Context, userID string, params pagination.Params) ([]*CourseDetail, int, error)
}
