package coursedomain

import (
	"errors"
	"learnflow_backend/internal/shared/testutil"
	"testing"

	. "github.com/smartystreets/goconvey/convey"
)

func TestCourseStatus(t *testing.T) {
	Convey("Course validation", t, func() {
		Convey("Is Valid", func() {
			So(DraftStatus.Valid(), ShouldBeTrue)
		})
		Convey("is invalid", func() {
			reason := CourseStatus("invalid")
			So(reason.Valid(), ShouldBeFalse)
		})
	})
}

func TestCourseReadinessChecks(t *testing.T) {
	Convey("Publish readiness checks", t, func() {
		testutil.RunFieldSpecs(
			testutil.Field("description", func(c *Course, v *string) { c.Description = v }, (*Course).checkDescriptionReady, testutil.ReadyCases("not empty", ErrInvalidDescription)),
			testutil.Field("seo title", func(c *Course, v *string) { c.SeoTitle = v }, (*Course).checkSeoTitleReady, testutil.ReadyCases("not empty", ErrInvalidSeoTitle)),
			testutil.Field("seo description", func(c *Course, v *string) { c.SeoDescription = v }, (*Course).checkSeoDescriptionReady, testutil.ReadyCases("not empty", ErrInvalidSeoDescription)),
		)

		Convey("title: a non-empty title is ready, an empty one is not", func() {
			course := Course{Title: "title"}
			So(course.checkTitleReady(), ShouldBeNil)

			course = Course{Title: ""}
			So(errors.Is(course.checkTitleReady(), ErrInvalidTitle), ShouldBeTrue)
		})
	})
}

func TestCourseCheckMediaReady(t *testing.T) {
	Convey("checkMediaReady", t, func() {
		Convey("invalid Media (both nil)", func() {
			notEmpty := "not empty"
			course := Course{Title: "title", Description: &notEmpty, SeoTitle: &notEmpty, SeoDescription: &notEmpty, ThumbnailURL: nil, PreviewVideoURL: nil}
			So(errors.Is(course.checkMediaReady(), ErrInvalidThumbnailURL), ShouldBeTrue)
			So(course.ReadyToPublish(), ShouldNotBeNil)
		})

		Convey("invalid Media (both empty)", func() {
			empty := ""
			notEmpty := "not empty"
			course := Course{Title: "title", Description: &notEmpty, SeoTitle: &notEmpty, SeoDescription: &notEmpty, ThumbnailURL: &empty, PreviewVideoURL: &empty}
			So(errors.Is(course.checkMediaReady(), ErrInvalidThumbnailURL), ShouldBeTrue)
			So(course.ReadyToPublish(), ShouldNotBeNil)
		})

		Convey("Valid Media (only ThumbnailURL set)", func() {
			notEmpty := "not empty"
			course := Course{Title: "title", Description: &notEmpty, SeoTitle: &notEmpty, SeoDescription: &notEmpty, ThumbnailURL: &notEmpty, PreviewVideoURL: nil}
			So(course.checkMediaReady(), ShouldBeNil)
			So(course.ReadyToPublish(), ShouldBeNil)
		})

		Convey("Valid Media (only PreviewVideoURL set)", func() {
			notEmpty := "not empty"
			course := Course{Title: "title", Description: &notEmpty, SeoTitle: &notEmpty, SeoDescription: &notEmpty, ThumbnailURL: nil, PreviewVideoURL: &notEmpty}
			So(course.checkMediaReady(), ShouldBeNil)
			So(course.ReadyToPublish(), ShouldBeNil)
		})

		Convey("Valid Media (both set)", func() {
			notEmpty := "not empty"
			course := Course{Title: "title", Description: &notEmpty, SeoTitle: &notEmpty, SeoDescription: &notEmpty, ThumbnailURL: &notEmpty, PreviewVideoURL: &notEmpty}
			So(course.checkMediaReady(), ShouldBeNil)
			So(course.ReadyToPublish(), ShouldBeNil)
		})
	})
}

func validCreateCourseRequest() CreateCourseRequest {
	return CreateCourseRequest{
		Slug:  "valid-slug",
		Title: "Title",
	}
}

func TestCreateCourseRequestFieldValidators(t *testing.T) {
	type req = CreateCourseRequest

	Convey("CreateCourseRequest field validators", t, func() {
		testutil.RunFieldSpecs(
			testutil.Field("slug", func(r *req, v *string) { r.Slug = *v }, (*req).validateSlug, []testutil.FieldCase[string]{
				testutil.Case("valid slug", testutil.Ptr("valid-slug"), nil),
				testutil.Case("empty slug", testutil.Ptr(""), ErrInvalidSlug),
				testutil.Case("malformed slug", testutil.Ptr("Not A Slug!"), ErrInvalidSlug),
			}),
			testutil.Field("title", func(r *req, v *string) { r.Title = *v }, (*req).validateTitle, []testutil.FieldCase[string]{
				testutil.Case("valid title", testutil.Ptr("Title"), nil),
				testutil.Case("empty title", testutil.Ptr(""), ErrInvalidTitle),
				testutil.Case("whitespace-only title", testutil.Ptr("   "), ErrInvalidTitle),
				testutil.Case("300 runes is valid (boundary)", testutil.Runes(300), nil),
				testutil.Case("301 runes is invalid (boundary)", testutil.Runes(301), ErrInvalidTitle),
			}),
			testutil.Field("description", func(r *req, v *string) { r.Description = v }, (*req).validateDescription, testutil.CreateTextCases(10000, ErrInvalidDescription)),
			testutil.Field("seo title", func(r *req, v *string) { r.SeoTitle = v }, (*req).validateSeoTitle, testutil.CreateTextCases(70, ErrInvalidSeoTitle)),
			testutil.Field("seo description", func(r *req, v *string) { r.SeoDescription = v }, (*req).validateSeoDescription, testutil.CreateTextCases(160, ErrInvalidSeoDescription)),
			testutil.Field("thumbnail URL", func(r *req, v *string) { r.ThumbnailURL = v }, (*req).validateThumbnailURL, testutil.CreateURLCases("image.png", ErrInvalidThumbnailURL)),
			testutil.Field("preview video URL", func(r *req, v *string) { r.PreviewVideoURL = v }, (*req).validatePreviewVideoURL, testutil.CreateURLCases("video.mp4", ErrInvalidPreviewVideoURL)),
			testutil.Field("og image URL", func(r *req, v *string) { r.OgImageURL = v }, (*req).validateOgImageURL, testutil.CreateURLCases("og.png", ErrInvalidOgImageURL)),
			testutil.Field("canonical URL", func(r *req, v *string) { r.CanonicalURL = v }, (*req).validateCanonicalURL, testutil.CreateURLCases("course", ErrInvalidCanonicalURL)),
		)

		testutil.RunFieldSpecs(
			testutil.Field("estimated minutes", func(r *req, v *int) { r.EstimatedMinutes = v }, (*req).validateEstimatedMinutes, testutil.CreateCountCases(30, ErrInvalidEstimatedMinutes)),
		)
	})
}

func TestCreateCourseRequestValidate(t *testing.T) {
	type req = CreateCourseRequest
	empty := func() *string { return testutil.Ptr("") }

	Convey("CreateCourseRequest.Validate", t, func() {
		testutil.RunMutations(validCreateCourseRequest, (*req).Validate,
			testutil.Unchanged[req]("all fields valid"),
			testutil.Mutation("invalid slug fails", func(r *req) { r.Slug = "" }, ErrInvalidSlug),
			testutil.Mutation("invalid title fails", func(r *req) { r.Title = "" }, ErrInvalidTitle),
			testutil.Mutation("invalid estimated minutes fails", func(r *req) { r.EstimatedMinutes = testutil.Ptr(0) }, ErrInvalidEstimatedMinutes),
			testutil.Mutation("invalid thumbnail URL fails", func(r *req) { r.ThumbnailURL = empty() }, ErrInvalidThumbnailURL),
			testutil.Mutation("invalid preview video URL fails", func(r *req) { r.PreviewVideoURL = empty() }, ErrInvalidPreviewVideoURL),
			testutil.Mutation("invalid og image URL fails", func(r *req) { r.OgImageURL = empty() }, ErrInvalidOgImageURL),
			testutil.Mutation("invalid canonical URL fails", func(r *req) { r.CanonicalURL = empty() }, ErrInvalidCanonicalURL),
		)
	})
}

func TestUpdateCourseRequestFieldValidators(t *testing.T) {
	type req = UpdateCourseRequest

	Convey("UpdateCourseRequest field validators", t, func() {
		testutil.RunFieldSpecs(
			testutil.Field("id", func(r *req, v *string) { r.ID = *v }, (*req).validateID, []testutil.FieldCase[string]{
				testutil.Case("valid ID", testutil.Ptr("b3f1c9e2-6a4d-4f2e-9c1a-2d5e7f8a9b0c"), nil),
				testutil.Case("empty ID", testutil.Ptr(""), ErrInvalidCourseID),
				testutil.Case("malformed (non-UUID) ID", testutil.Ptr("course-id"), ErrInvalidCourseID),
			}),
			testutil.Field("slug", func(r *req, v *string) { r.Slug = v }, (*req).validateSlug, []testutil.FieldCase[string]{
				testutil.Case[string]("nil is valid", nil, nil),
				testutil.Case("empty is invalid", testutil.Ptr(""), ErrInvalidSlug),
				testutil.Case("malformed is invalid", testutil.Ptr("Not A Slug!"), ErrInvalidSlug),
				testutil.Case("valid slug", testutil.Ptr("valid-slug"), nil),
			}),
			testutil.Field("title", func(r *req, v *string) { r.Title = v }, (*req).validateTitle, []testutil.FieldCase[string]{
				testutil.Case[string]("nil is valid", nil, nil),
				testutil.Case("whitespace-only is invalid", testutil.Ptr("   "), ErrInvalidTitle),
				testutil.Case("valid title", testutil.Ptr("Title"), nil),
				testutil.Case("300 runes is valid (boundary)", testutil.Runes(300), nil),
				testutil.Case("301 runes is invalid (boundary)", testutil.Runes(301), ErrInvalidTitle),
			}),
			testutil.Field("description", func(r *req, v *string) { r.Description = v }, (*req).validateDescription, testutil.UpdateTextCases(10000, ErrInvalidDescription)),
			testutil.Field("thumbnail URL", func(r *req, v *string) { r.ThumbnailURL = v }, (*req).validateThumbnailURL, testutil.UpdateURLCases("image.png", ErrInvalidThumbnailURL)),
			testutil.Field("preview video URL", func(r *req, v *string) { r.PreviewVideoURL = v }, (*req).validatePreviewVideoURL, testutil.UpdateURLCases("video.mp4", ErrInvalidPreviewVideoURL)),
			testutil.Field("seo title", func(r *req, v *string) { r.SeoTitle = v }, (*req).validateSeoTitle, testutil.UpdateTextCases(70, ErrInvalidSeoTitle)),
			testutil.Field("seo description", func(r *req, v *string) { r.SeoDescription = v }, (*req).validateSeoDescription, testutil.UpdateTextCases(160, ErrInvalidSeoDescription)),
			testutil.Field("og image URL", func(r *req, v *string) { r.OgImageURL = v }, (*req).validateOgImageURL, testutil.UpdateURLCases("og.png", ErrInvalidOgImageURL)),
			testutil.Field("canonical URL", func(r *req, v *string) { r.CanonicalURL = v }, (*req).validateCanonicalURL, testutil.UpdateURLCases("course", ErrInvalidCanonicalURL)),
		)

		testutil.RunFieldSpecs(
			testutil.Field("estimated minutes", func(r *req, v *int) { r.EstimatedMinutes = v }, (*req).validateEstimatedMinutes, testutil.UpdateCountCases(30, ErrInvalidEstimatedMinutes)),
		)
	})
}

func TestUpdateCourseRequestValidate(t *testing.T) {
	type req = UpdateCourseRequest
	valid := func() req { return req{ID: "b3f1c9e2-6a4d-4f2e-9c1a-2d5e7f8a9b0c"} }
	empty := func() *string { return testutil.Ptr("") }

	Convey("UpdateCourseRequest.Validate", t, func() {
		testutil.RunMutations(valid, (*req).Validate,
			testutil.Unchanged[req]("all nil fields except ID is valid"),
			testutil.Mutation("missing ID fails", func(r *req) { r.ID = "" }, ErrInvalidCourseID),
			testutil.Mutation("malformed (non-UUID) ID fails", func(r *req) { r.ID = "course-id" }, ErrInvalidCourseID),
			testutil.Mutation("invalid slug fails", func(r *req) { r.Slug = empty() }, ErrInvalidSlug),
			testutil.Mutation("invalid title fails", func(r *req) { r.Title = testutil.Ptr("  ") }, ErrInvalidTitle),
			testutil.Mutation("invalid description fails", func(r *req) { r.Description = empty() }, ErrInvalidDescription),
			testutil.Mutation("invalid seo title fails", func(r *req) { r.SeoTitle = empty() }, ErrInvalidSeoTitle),
			testutil.Mutation("invalid seo description fails", func(r *req) { r.SeoDescription = empty() }, ErrInvalidSeoDescription),
			testutil.Mutation("invalid estimated minutes fails", func(r *req) { r.EstimatedMinutes = testutil.Ptr(-5) }, ErrInvalidEstimatedMinutes),
		)
	})
}

func TestUpdateCourseRequestApply(t *testing.T) {
	Convey("UpdateCourseRequest.Apply", t, func() {
		Convey("nil fields leave course unchanged", func() {
			course := Course{
				ID:               "course-id",
				Slug:             "old-slug",
				Title:            "Old Title",
				EstimatedMinutes: nil,
				IsIndexable:      true,
			}
			req := UpdateCourseRequest{ID: "course-id"}
			req.Apply(&course)

			So(course.Slug, ShouldEqual, "old-slug")
			So(course.Title, ShouldEqual, "Old Title")
			So(course.IsIndexable, ShouldBeTrue)
		})

		Convey("non-nil fields overwrite course fields", func() {
			oldMinutes := 10
			course := Course{
				ID:               "course-id",
				Slug:             "old-slug",
				Title:            "Old Title",
				Description:      nil,
				ThumbnailURL:     nil,
				PreviewVideoURL:  nil,
				EstimatedMinutes: &oldMinutes,
				SeoTitle:         nil,
				SeoDescription:   nil,
				OgImageURL:       nil,
				CanonicalURL:     nil,
				IsIndexable:      false,
			}

			newSlug := "new-slug"
			newTitle := "New Title"
			newDescription := "New Description"
			newThumbnailURL := "https://example.com/thumb.png"
			newPreviewVideoURL := "https://example.com/video.mp4"
			newMinutes := 45
			newSeoTitle := "New SEO Title"
			newSeoDescription := "New SEO Description"
			newOgImageURL := "https://example.com/og.png"
			newCanonicalURL := "https://example.com/course"
			newIsIndexable := true

			req := UpdateCourseRequest{
				ID:               "course-id",
				Slug:             &newSlug,
				Title:            &newTitle,
				Description:      &newDescription,
				ThumbnailURL:     &newThumbnailURL,
				PreviewVideoURL:  &newPreviewVideoURL,
				EstimatedMinutes: &newMinutes,
				SeoTitle:         &newSeoTitle,
				SeoDescription:   &newSeoDescription,
				OgImageURL:       &newOgImageURL,
				CanonicalURL:     &newCanonicalURL,
				IsIndexable:      &newIsIndexable,
			}
			req.Apply(&course)

			So(course.Slug, ShouldEqual, newSlug)
			So(course.Title, ShouldEqual, newTitle)
			So(course.Description, ShouldEqual, &newDescription)
			So(course.ThumbnailURL, ShouldEqual, &newThumbnailURL)
			So(course.PreviewVideoURL, ShouldEqual, &newPreviewVideoURL)
			So(course.EstimatedMinutes, ShouldEqual, &newMinutes)
			So(course.SeoTitle, ShouldEqual, &newSeoTitle)
			So(course.SeoDescription, ShouldEqual, &newSeoDescription)
			So(course.OgImageURL, ShouldEqual, &newOgImageURL)
			So(course.CanonicalURL, ShouldEqual, &newCanonicalURL)
			So(course.IsIndexable, ShouldBeTrue)
		})
	})
}
