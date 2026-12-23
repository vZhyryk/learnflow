package progressdomain

import "time"

// Status is the progress state of a course or content item; mirrored by the *_status_check constraints.
type Status string

// Allowed progress statuses.
const (
	StatusNotStarted Status = "not_started"
	StatusInProgress Status = "in_progress"
	StatusCompleted  Status = "completed"
)

// CourseProgress is a course the user has access to with the user's progress in it.
type CourseProgress struct {
	CourseID         string     `json:"course_id"`
	Slug             string     `json:"slug"`
	Title            string     `json:"title"`
	ThumbnailURL     *string    `json:"thumbnail_url"`
	ProgressPercent  int        `json:"progress_percent"`
	Status           Status     `json:"status"`
	LastInteractedAt *time.Time `json:"last_interacted_at"`
	AccessExpiresAt  *time.Time `json:"access_expires_at"`
}

// ItemProgress is one content item of a course with the user's state of it.
type ItemProgress struct {
	ContentItemID string     `json:"content_item_id"`
	Title         string     `json:"title"`
	Position      int        `json:"position"`
	IsRequired    bool       `json:"is_required"`
	Status        Status     `json:"status"`
	CompletedAt   *time.Time `json:"completed_at"`
}

// CourseDetail is a course with the user's progress and the state of every content item in it.
type CourseDetail struct {
	CourseProgress
	Items []ItemProgress `json:"items"`
}

// CompletedContent is the stored result of marking a content item completed.
type CompletedContent struct {
	CompletedAt      time.Time
	AlreadyCompleted bool
}

// CourseChange is the progress of one course right after a content item was completed.
type CourseChange struct {
	CourseID        string `json:"course_id"`
	Slug            string `json:"slug"`
	ProgressPercent int    `json:"progress_percent"`
	Status          Status `json:"status"`
	JustCompleted   bool   `json:"-"`
}

// CompleteResult is the answer to marking a content item completed.
type CompleteResult struct {
	ContentItemID string         `json:"content_item_id"`
	Status        Status         `json:"status"`
	CompletedAt   time.Time      `json:"completed_at"`
	Courses       []CourseChange `json:"courses"`
}
