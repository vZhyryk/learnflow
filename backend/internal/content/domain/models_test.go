package contentdomain

import (
	"errors"
	"learnflow_backend/internal/shared/testutil"
	"testing"

	. "github.com/smartystreets/goconvey/convey"
)

func TestContentItemStatusValid(t *testing.T) {
	Convey("ContentItemStatus.Valid", t, func() {
		Convey("known statuses are valid", func() {
			So(DraftStatus.Valid(), ShouldBeTrue)
			So(PublishedStatus.Valid(), ShouldBeTrue)
			So(ArchivedStatus.Valid(), ShouldBeTrue)
		})

		Convey("unknown status is invalid", func() {
			status := ContentItemStatus("invalid")
			So(status.Valid(), ShouldBeFalse)
		})
	})
}

func TestContentTypeValid(t *testing.T) {
	Convey("ContentType.Valid", t, func() {
		Convey("known types are valid", func() {
			So(VideoContent.Valid(), ShouldBeTrue)
			So(BookContent.Valid(), ShouldBeTrue)
			So(PresentationContent.Valid(), ShouldBeTrue)
		})

		Convey("unknown type is invalid", func() {
			contentType := ContentType("invalid")
			So(contentType.Valid(), ShouldBeFalse)
		})
	})
}

func TestContentItemReadinessChecks(t *testing.T) {
	Convey("Publish readiness checks", t, func() {
		testutil.RunFieldSpecs(
			testutil.Field("description", func(i *ContentItem, v *string) { i.Description = v }, (*ContentItem).checkDescriptionReady, testutil.ReadyCases("not empty", ErrInvalidDescription)),
			testutil.Field("thumbnail URL", func(i *ContentItem, v *string) { i.ThumbnailURL = v }, (*ContentItem).checkThumbnailURL, testutil.ReadyCases("https://example.com/thumb.png", ErrInvalidThumbnailURL)),
			testutil.Field("seo title", func(i *ContentItem, v *string) { i.SeoTitle = v }, (*ContentItem).checkSeoTitleReady, testutil.ReadyCases("not empty", ErrInvalidSeoTitle)),
			testutil.Field("seo description", func(i *ContentItem, v *string) { i.SeoDescription = v }, (*ContentItem).checkSeoDescriptionReady, testutil.ReadyCases("not empty", ErrInvalidSeoDescription)),
			testutil.Field("video URL", func(i *ContentItem, v *string) { i.ContentType, i.VideoURL = VideoContent, v }, (*ContentItem).checkMediaReady, testutil.ReadyCases("https://example.com/video.mp4", ErrInvalidMedia)),
			testutil.Field("book body", func(i *ContentItem, v *string) { i.ContentType, i.Body = BookContent, v }, (*ContentItem).checkMediaReady, testutil.ReadyCases("book contents", ErrInvalidMedia)),
			testutil.Field("presentation file URL", func(i *ContentItem, v *string) { i.ContentType, i.FileURL = PresentationContent, v }, (*ContentItem).checkMediaReady, testutil.ReadyCases("https://example.com/presentation.pdf", ErrInvalidMedia)),
		)

		Convey("title: a non-empty title is ready, an empty one is not", func() {
			item := ContentItem{Title: "title"}
			So(item.checkTitleReady(), ShouldBeNil)

			item = ContentItem{Title: ""}
			So(errors.Is(item.checkTitleReady(), ErrInvalidTitle), ShouldBeTrue)
		})

		Convey("media: an unknown or empty content type is not ready", func() {
			item := ContentItem{Title: "title", ContentType: ContentType("")}
			So(errors.Is(item.checkMediaReady(), ErrInvalidMedia), ShouldBeTrue)
		})
	})
}

func TestContentItemReadyToPublish(t *testing.T) {
	complete := func() ContentItem {
		notEmpty := "not empty"
		return ContentItem{
			Title: "title", Description: &notEmpty, ThumbnailURL: &notEmpty, SeoTitle: &notEmpty, SeoDescription: &notEmpty,
			ContentType: VideoContent, VideoURL: testutil.Ptr("https://example.com/video.mp4"),
		}
	}

	Convey("ReadyToPublish", t, func() {
		testutil.RunMutations(complete, (*ContentItem).ReadyToPublish,
			testutil.Unchanged[ContentItem]("all fields valid for video content type"),
			testutil.Mutation("missing media fails", func(i *ContentItem) { i.VideoURL = nil }, ErrInvalidMedia),
			testutil.Mutation("missing thumbnail fails", func(i *ContentItem) { i.ThumbnailURL = nil }, ErrInvalidThumbnailURL),
		)
	})
}

func validCreateContentItemRequest() CreateContentItemRequest {
	videoURL := "https://example.com/video.mp4"
	return CreateContentItemRequest{
		Slug:        "valid-slug",
		Title:       "Title",
		ContentType: VideoContent,
		VideoURL:    &videoURL,
	}
}

func TestCreateContentItemRequestFieldValidators(t *testing.T) {
	type req = CreateContentItemRequest

	Convey("CreateContentItemRequest field validators", t, func() {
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
			testutil.Field("og image URL", func(r *req, v *string) { r.OgImageURL = v }, (*req).validateOgImageURL, testutil.CreateURLCases("og.png", ErrInvalidOgImageURL)),
			testutil.Field("canonical URL", func(r *req, v *string) { r.CanonicalURL = v }, (*req).validateCanonicalURL, testutil.CreateURLCases("content-item", ErrInvalidCanonicalURL)),
			testutil.Field("file URL", func(r *req, v *string) { r.FileURL = v }, (*req).validateFileURL, testutil.CreateURLCases("book.pdf", ErrInvalidMedia)),
			testutil.Field("video URL", func(r *req, v *string) { r.VideoURL = v }, (*req).validateVideoURL, testutil.CreateURLCases("video.mp4", ErrInvalidMedia)),
			testutil.Field("body", func(r *req, v *string) { r.Body = v }, (*req).validateBody, testutil.CreateTextCases(10000, ErrInvalidMedia)),
		)

		testutil.RunFieldSpecs(
			testutil.Field("estimated minutes", func(r *req, v *int) { r.EstimatedMinutes = v }, (*req).validateEstimatedMinutes, testutil.CreateCountCases(30, ErrInvalidEstimatedMinutes)),
			testutil.Field("estimated pages", func(r *req, v *int) { r.EstimatedPages = v }, (*req).validateEstimatedPages, testutil.CreateCountCases(120, ErrInvalidEstimatedPages)),
		)
	})
}

func TestCreateContentItemRequestValidate(t *testing.T) {
	type req = CreateContentItemRequest
	empty := func() *string { return testutil.Ptr("") }

	Convey("CreateContentItemRequest.Validate", t, func() {
		testutil.RunMutations(validCreateContentItemRequest, (*req).Validate,
			testutil.Unchanged[req]("all fields valid"),
			testutil.Mutation("invalid slug fails", func(r *req) { r.Slug = "" }, ErrInvalidSlug),
			testutil.Mutation("invalid title fails", func(r *req) { r.Title = "" }, ErrInvalidTitle),
			testutil.Mutation("invalid estimated minutes fails", func(r *req) { r.EstimatedMinutes = testutil.Ptr(0) }, ErrInvalidEstimatedMinutes),
			testutil.Mutation("invalid estimated pages fails", func(r *req) { r.EstimatedPages = testutil.Ptr(0) }, ErrInvalidEstimatedPages),
			testutil.Mutation("invalid thumbnail URL fails", func(r *req) { r.ThumbnailURL = empty() }, ErrInvalidThumbnailURL),
			testutil.Mutation("invalid og image URL fails", func(r *req) { r.OgImageURL = empty() }, ErrInvalidOgImageURL),
			testutil.Mutation("invalid canonical URL fails", func(r *req) { r.CanonicalURL = empty() }, ErrInvalidCanonicalURL),
			testutil.Mutation("invalid file URL fails", func(r *req) { r.FileURL = empty() }, ErrInvalidMedia),
			testutil.Mutation("invalid video URL fails", func(r *req) { r.VideoURL = empty() }, ErrInvalidMedia),
			testutil.Mutation("invalid body fails", func(r *req) { r.Body = empty() }, ErrInvalidMedia),
		)
	})
}

func TestUpdateContentItemRequestFieldValidators(t *testing.T) {
	type req = UpdateContentItemRequest

	Convey("UpdateContentItemRequest field validators", t, func() {
		testutil.RunFieldSpecs(
			testutil.Field("id", func(r *req, v *string) { r.ID = *v }, (*req).validateID, []testutil.FieldCase[string]{
				testutil.Case("valid ID", testutil.Ptr("b3f1c9e2-6a4d-4f2e-9c1a-2d5e7f8a9b0c"), nil),
				testutil.Case("empty ID", testutil.Ptr(""), ErrInvalidContentItemID),
				testutil.Case("malformed (non-UUID) ID", testutil.Ptr("content-item-id"), ErrInvalidContentItemID),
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
			testutil.Field("seo title", func(r *req, v *string) { r.SeoTitle = v }, (*req).validateSeoTitle, testutil.UpdateTextCases(70, ErrInvalidSeoTitle)),
			testutil.Field("seo description", func(r *req, v *string) { r.SeoDescription = v }, (*req).validateSeoDescription, testutil.UpdateTextCases(160, ErrInvalidSeoDescription)),
			testutil.Field("thumbnail URL", func(r *req, v *string) { r.ThumbnailURL = v }, (*req).validateThumbnailURL, testutil.UpdateURLCases("image.png", ErrInvalidThumbnailURL)),
			testutil.Field("og image URL", func(r *req, v *string) { r.OgImageURL = v }, (*req).validateOgImageURL, testutil.UpdateURLCases("og.png", ErrInvalidOgImageURL)),
			testutil.Field("canonical URL", func(r *req, v *string) { r.CanonicalURL = v }, (*req).validateCanonicalURL, testutil.UpdateURLCases("content-item", ErrInvalidCanonicalURL)),
			testutil.Field("file URL", func(r *req, v *string) { r.FileURL = v }, (*req).validateFileURL, testutil.UpdateURLCases("book.pdf", ErrInvalidMedia)),
			testutil.Field("video URL", func(r *req, v *string) { r.VideoURL = v }, (*req).validateVideoURL, testutil.UpdateURLCases("video.mp4", ErrInvalidMedia)),
			testutil.Field("body", func(r *req, v *string) { r.Body = v }, (*req).validateBody, testutil.UpdateTextCases(10000, ErrInvalidMedia)),
		)

		testutil.RunFieldSpecs(
			testutil.Field("estimated minutes", func(r *req, v *int) { r.EstimatedMinutes = v }, (*req).validateEstimatedMinutes, testutil.UpdateCountCases(30, ErrInvalidEstimatedMinutes)),
			testutil.Field("estimated pages", func(r *req, v *int) { r.EstimatedPages = v }, (*req).validateEstimatedPages, testutil.UpdateCountCases(120, ErrInvalidEstimatedPages)),
		)
	})
}

func TestUpdateContentItemRequestValidate(t *testing.T) {
	type req = UpdateContentItemRequest
	valid := func() req { return req{ID: "b3f1c9e2-6a4d-4f2e-9c1a-2d5e7f8a9b0c"} }
	empty := func() *string { return testutil.Ptr("") }

	Convey("UpdateContentItemRequest.Validate", t, func() {
		testutil.RunMutations(valid, (*req).Validate,
			testutil.Unchanged[req]("all nil fields except ID is valid"),
			testutil.Mutation("missing ID fails", func(r *req) { r.ID = "" }, ErrInvalidContentItemID),
			testutil.Mutation("malformed (non-UUID) ID fails", func(r *req) { r.ID = "content-item-id" }, ErrInvalidContentItemID),
			testutil.Mutation("invalid slug fails", func(r *req) { r.Slug = empty() }, ErrInvalidSlug),
			testutil.Mutation("invalid title fails", func(r *req) { r.Title = testutil.Ptr("  ") }, ErrInvalidTitle),
			testutil.Mutation("invalid description fails", func(r *req) { r.Description = empty() }, ErrInvalidDescription),
			testutil.Mutation("invalid seo title fails", func(r *req) { r.SeoTitle = empty() }, ErrInvalidSeoTitle),
			testutil.Mutation("invalid seo description fails", func(r *req) { r.SeoDescription = empty() }, ErrInvalidSeoDescription),
			testutil.Mutation("invalid estimated minutes fails", func(r *req) { r.EstimatedMinutes = testutil.Ptr(-5) }, ErrInvalidEstimatedMinutes),
			testutil.Mutation("invalid estimated pages fails", func(r *req) { r.EstimatedPages = testutil.Ptr(-5) }, ErrInvalidEstimatedPages),
			testutil.Mutation("invalid file URL fails", func(r *req) { r.FileURL = empty() }, ErrInvalidMedia),
			testutil.Mutation("invalid video URL fails", func(r *req) { r.VideoURL = empty() }, ErrInvalidMedia),
			testutil.Mutation("invalid body fails", func(r *req) { r.Body = empty() }, ErrInvalidMedia),
		)
	})
}

func TestUpdateContentItemRequestApplyNilFields(t *testing.T) {
	Convey("UpdateContentItemRequest.Apply: nil fields leave ContentItem unchanged", t, func() {
		item := ContentItem{
			ID:               "content-item-id",
			Slug:             "old-slug",
			Title:            "Old Title",
			ContentType:      VideoContent,
			EstimatedMinutes: nil,
			IsIndexable:      true,
		}
		req := UpdateContentItemRequest{ID: "content-item-id"}
		req.Apply(&item)

		So(item.Slug, ShouldEqual, "old-slug")
		So(item.Title, ShouldEqual, "Old Title")
		So(item.ContentType, ShouldEqual, VideoContent)
		So(item.IsIndexable, ShouldBeTrue)
	})
}

func TestUpdateContentItemRequestApplyNonNilFields(t *testing.T) {
	Convey("UpdateContentItemRequest.Apply: non-nil fields overwrite ContentItem fields", t, func() {
		oldMinutes := 10
		oldPages := 5
		item := ContentItem{
			ID:               "content-item-id",
			Slug:             "old-slug",
			Title:            "Old Title",
			ContentType:      VideoContent,
			Description:      nil,
			ThumbnailURL:     nil,
			Body:             nil,
			VideoURL:         nil,
			FileURL:          nil,
			EstimatedMinutes: &oldMinutes,
			EstimatedPages:   &oldPages,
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
		newBody := "New body"
		newVideoURL := "https://example.com/video.mp4"
		newFileURL := "https://example.com/book.pdf"
		newMinutes := 45
		newPages := 90
		newSeoTitle := "New SEO Title"
		newSeoDescription := "New SEO Description"
		newOgImageURL := "https://example.com/og.png"
		newCanonicalURL := "https://example.com/content-item"
		newIsIndexable := true

		req := UpdateContentItemRequest{
			ID:               "content-item-id",
			Slug:             &newSlug,
			Title:            &newTitle,
			Description:      &newDescription,
			ThumbnailURL:     &newThumbnailURL,
			Body:             &newBody,
			VideoURL:         &newVideoURL,
			FileURL:          &newFileURL,
			EstimatedMinutes: &newMinutes,
			EstimatedPages:   &newPages,
			SeoTitle:         &newSeoTitle,
			SeoDescription:   &newSeoDescription,
			OgImageURL:       &newOgImageURL,
			CanonicalURL:     &newCanonicalURL,
			IsIndexable:      &newIsIndexable,
		}
		req.Apply(&item)

		So(item.Slug, ShouldEqual, newSlug)
		So(item.Title, ShouldEqual, newTitle)
		So(item.ContentType, ShouldEqual, VideoContent) // content_type is create-only, not patchable
		So(item.Description, ShouldEqual, &newDescription)
		So(item.ThumbnailURL, ShouldEqual, &newThumbnailURL)
		So(item.Body, ShouldEqual, &newBody)
		So(item.VideoURL, ShouldEqual, &newVideoURL)
		So(item.FileURL, ShouldEqual, &newFileURL)
		So(item.EstimatedMinutes, ShouldEqual, &newMinutes)
		So(item.EstimatedPages, ShouldEqual, &newPages)
		So(item.SeoTitle, ShouldEqual, &newSeoTitle)
		So(item.SeoDescription, ShouldEqual, &newSeoDescription)
		So(item.OgImageURL, ShouldEqual, &newOgImageURL)
		So(item.CanonicalURL, ShouldEqual, &newCanonicalURL)
		So(item.IsIndexable, ShouldBeTrue)
	})
}
