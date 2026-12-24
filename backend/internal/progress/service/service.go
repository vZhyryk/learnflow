package progressservice

import (
	"context"
	"errors"
	"fmt"

	activitydomain "learnflow_backend/internal/activity/domain"
	progressdomain "learnflow_backend/internal/progress/domain"
	apperrors "learnflow_backend/internal/shared/errors"
	"learnflow_backend/internal/shared/pagination"
)

// Service implements progressdomain.Service.
type Service struct {
	repo       progressdomain.Repository
	content    progressdomain.ContentChecker
	access     progressdomain.AccessChecker
	activity   progressdomain.ActivityRecorder
	transactor progressdomain.Transactor
}

var _ progressdomain.Service = (*Service)(nil)

// New returns a new Service wired to the given repository, access checker, activity log and transactor.
func New(repo progressdomain.Repository, content progressdomain.ContentChecker, access progressdomain.AccessChecker, activity progressdomain.ActivityRecorder, transactor progressdomain.Transactor) *Service {
	return &Service{repo: repo, content: content, access: access, activity: activity, transactor: transactor}
}

// CompleteContent marks a content item completed for the user and recalculates every course of the user that holds it.
// Completing an item again changes nothing and logs nothing new.
func (s *Service) CompleteContent(ctx context.Context, userID, contentID string) (*progressdomain.CompleteResult, error) {
	exists, err := s.content.CheckIfContentItemExistsActiveByID(ctx, contentID)
	if err != nil {
		return nil, fmt.Errorf("service.CompleteContent: content: %w", err)
	}
	if !exists {
		return nil, progressdomain.ErrContentNotFound
	}

	allowed, err := s.access.HasAccessContent(ctx, userID, contentID)
	if err != nil {
		return nil, fmt.Errorf("service.CompleteContent: access: %w", err)
	}
	if !allowed {
		return nil, progressdomain.ErrNoAccess
	}

	var result *progressdomain.CompleteResult
	err = s.transactor.InTransaction(ctx, func(ctx context.Context) error {
		var txErr error
		result, txErr = s.completeInTx(ctx, userID, contentID)

		return txErr
	})
	if err != nil {
		return nil, err
	}

	return result, nil
}

func (s *Service) completeInTx(ctx context.Context, userID, contentID string) (*progressdomain.CompleteResult, error) {
	if err := s.repo.LockUserProgress(ctx, userID); err != nil {
		return nil, fmt.Errorf("service.CompleteContent: lock: %w", err)
	}

	done, err := s.repo.CompleteContent(ctx, userID, contentID)
	if err != nil {
		return nil, fmt.Errorf("service.CompleteContent: complete: %w", err)
	}

	changes, err := s.repo.RecalculateCoursesByContent(ctx, userID, contentID)
	if err != nil {
		return nil, fmt.Errorf("service.CompleteContent: recalculate: %w", err)
	}

	if !done.AlreadyCompleted {
		if err = s.recordCompleted(ctx, userID, activitydomain.ResourceTypeContent, contentID); err != nil {
			return nil, fmt.Errorf("service.CompleteContent: activity log: %w", err)
		}
	}
	if err = s.recordCompletedCourses(ctx, userID, changes); err != nil {
		return nil, fmt.Errorf("service.CompleteContent: activity log: %w", err)
	}

	return &progressdomain.CompleteResult{
		ContentItemID: contentID,
		Status:        progressdomain.StatusCompleted,
		CompletedAt:   done.CompletedAt,
		Courses:       nonNil(changes),
	}, nil
}

func (s *Service) recordCompleted(ctx context.Context, userID string, resource activitydomain.ResourceType, resourceID string) error {
	return s.activity.InsertLog(ctx, &userID, string(activitydomain.EventTypeComplete), string(resource), resourceID, nil)
}

// ListMyCourses returns the courses the user has access to with their progress.
func (s *Service) ListMyCourses(ctx context.Context, userID string, params pagination.Params) ([]*progressdomain.CourseProgress, int, error) {
	courses, total, err := s.repo.ListUserCourses(ctx, userID, params)
	if err != nil {
		return nil, 0, fmt.Errorf("service.ListMyCourses: %w", err)
	}

	return courses, total, nil
}

// GetMyCourse returns one course the user has access to with the state of every item in it.
func (s *Service) GetMyCourse(ctx context.Context, userID, slug string) (*progressdomain.CourseDetail, error) {
	course, err := s.repo.GetUserCourse(ctx, userID, slug)
	if errors.Is(err, apperrors.ErrNotFound) {
		return nil, progressdomain.ErrCourseNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("service.GetMyCourse: %w", err)
	}
	course.Items = nonNil(course.Items)

	return course, nil
}

// GetUserProgress returns the courses of any user with their progress and the state of every item, for admins.
func (s *Service) GetUserProgress(ctx context.Context, userID string, params pagination.Params) ([]*progressdomain.CourseDetail, int, error) {
	exists, err := s.repo.UserExists(ctx, userID)
	if err != nil {
		return nil, 0, fmt.Errorf("service.GetUserProgress: user: %w", err)
	}
	if !exists {
		return nil, 0, progressdomain.ErrUserNotFound
	}

	courses, total, err := s.repo.ListUserCourses(ctx, userID, params)
	if err != nil {
		return nil, 0, fmt.Errorf("service.GetUserProgress: courses: %w", err)
	}

	ids := make([]string, len(courses))
	for i, course := range courses {
		ids[i] = course.CourseID
	}

	items, err := s.repo.GetCourseItems(ctx, userID, ids)
	if err != nil {
		return nil, 0, fmt.Errorf("service.GetUserProgress: items: %w", err)
	}

	details := make([]*progressdomain.CourseDetail, len(courses))
	for i, course := range courses {
		details[i] = &progressdomain.CourseDetail{CourseProgress: *course, Items: nonNil(items[course.CourseID])}
	}

	return details, total, nil
}

// nonNil keeps an empty list serialized as [] instead of null.
func nonNil[T any](list []T) []T {
	if list == nil {
		return []T{}
	}

	return list
}

// SyncCourseCompletion records a course the user has just gained access to as completed when every required item
// was already done. It must run inside the caller's transaction, after the access is written.
func (s *Service) SyncCourseCompletion(ctx context.Context, userID, courseID string) error {
	if err := s.repo.LockUserProgress(ctx, userID); err != nil {
		return fmt.Errorf("service.SyncCourseCompletion: lock: %w", err)
	}

	changes, err := s.repo.RecalculateCourseByID(ctx, userID, courseID)
	if err != nil {
		return fmt.Errorf("service.SyncCourseCompletion: recalculate: %w", err)
	}

	if err = s.recordCompletedCourses(ctx, userID, changes); err != nil {
		return fmt.Errorf("service.SyncCourseCompletion: activity log: %w", err)
	}

	return nil
}

func (s *Service) recordCompletedCourses(ctx context.Context, userID string, changes []progressdomain.CourseChange) error {
	for _, change := range changes {
		if !change.JustCompleted {
			continue
		}
		if err := s.recordCompleted(ctx, userID, activitydomain.ResourceTypeCourse, change.CourseID); err != nil {
			return err
		}
	}

	return nil
}
