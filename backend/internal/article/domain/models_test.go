package articledomain

import (
	"errors"
	"learnflow_backend/internal/shared/testutil"
	"testing"

	. "github.com/smartystreets/goconvey/convey"
)

func TestArticleStatusValid(t *testing.T) {
	Convey("ArticleStatus.Valid", t, func() {
		Convey("known statuses are valid", func() {
			So(DraftStatus.Valid(), ShouldBeTrue)
			So(PublishedStatus.Valid(), ShouldBeTrue)
			So(ArchivedStatus.Valid(), ShouldBeTrue)
		})

		Convey("unknown status is invalid", func() {
			status := ArticleStatus("invalid")
			So(status.Valid(), ShouldBeFalse)
		})
	})
}

func TestArticleReadinessChecks(t *testing.T) {
	Convey("Publish readiness checks", t, func() {
		testutil.RunFieldSpecs(
			testutil.Field("seo title", func(a *Article, v *string) { a.SeoTitle = v }, (*Article).checkSeoTitleReady, testutil.ReadyCases("not empty", ErrInvalidSeoTitle)),
			testutil.Field("seo description", func(a *Article, v *string) { a.SeoDescription = v }, (*Article).checkSeoDescriptionReady, testutil.ReadyCases("not empty", ErrInvalidSeoDescription)),
			testutil.Field("description", func(a *Article, v *string) { a.Description = v }, (*Article).checkDescription, testutil.ReadyCases("article description", ErrInvalidDescription)),
			testutil.Field("body", func(a *Article, v *string) {
				if v != nil {
					a.Body = *v
				}
			}, (*Article).checkBody, testutil.ReadyCases("article body", ErrInvalidBody)),
		)

		Convey("title: a non-empty title is ready, an empty one is not", func() {
			item := Article{Title: "title"}
			So(item.checkTitleReady(), ShouldBeNil)

			item = Article{Title: ""}
			So(errors.Is(item.checkTitleReady(), ErrInvalidTitle), ShouldBeTrue)
		})
	})
}

func TestArticleReadyToPublish(t *testing.T) {
	complete := func() Article {
		notEmpty := "not empty"
		return Article{Title: "title", Description: &notEmpty, Body: notEmpty, SeoTitle: &notEmpty, SeoDescription: &notEmpty}
	}

	Convey("ReadyToPublish", t, func() {
		testutil.RunMutations(complete, (*Article).ReadyToPublish,
			testutil.Unchanged[Article]("all fields valid"),
			testutil.Mutation("missing body fails", func(a *Article) { a.Body = "" }, ErrInvalidBody),
			testutil.Mutation("missing description fails", func(a *Article) { a.Description = nil }, ErrInvalidDescription),
		)
	})
}

func validCreateArticleRequest() CreateArticleRequest {
	description := "article description"
	return CreateArticleRequest{
		Slug:        "valid-slug",
		Title:       "Title",
		Body:        "article body",
		Description: &description,
	}
}

func TestCreateArticleRequestFieldValidators(t *testing.T) {
	type req = CreateArticleRequest

	Convey("CreateArticleRequest field validators", t, func() {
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
			testutil.Field("seo title", func(r *req, v *string) { r.SeoTitle = v }, (*req).validateSeoTitle, testutil.CreateTextCases(70, ErrInvalidSeoTitle)),
			testutil.Field("seo description", func(r *req, v *string) { r.SeoDescription = v }, (*req).validateSeoDescription, testutil.CreateTextCases(160, ErrInvalidSeoDescription)),
			testutil.Field("og image URL", func(r *req, v *string) { r.OgImageURL = v }, (*req).validateOgImageURL, testutil.CreateURLCases("og.png", ErrInvalidOgImageURL)),
			testutil.Field("body", func(r *req, v *string) { r.Body = *v }, (*req).validateBody, []testutil.FieldCase[string]{
				testutil.Case("empty is invalid", testutil.Ptr(""), ErrInvalidBody),
				testutil.Case("10000 runes is valid (boundary)", testutil.Runes(10000), nil),
				testutil.Case("10001 runes is invalid (boundary)", testutil.Runes(10001), ErrInvalidBody),
			}),
			testutil.Field("description", func(r *req, v *string) { r.Description = v }, (*req).validateDescription, []testutil.FieldCase[string]{
				testutil.Case[string]("nil is valid", nil, nil),
				testutil.Case("empty is invalid", testutil.Ptr(""), ErrInvalidDescription),
				testutil.Case("non-empty is valid", testutil.Ptr("description"), nil),
			}),
		)
	})
}

func TestCreateArticleRequestValidate(t *testing.T) {
	type req = CreateArticleRequest

	Convey("CreateArticleRequest.Validate", t, func() {
		testutil.RunMutations(validCreateArticleRequest, (*req).Validate,
			testutil.Unchanged[req]("all fields valid"),
			testutil.Mutation("invalid slug fails", func(r *req) { r.Slug = "" }, ErrInvalidSlug),
			testutil.Mutation("invalid title fails", func(r *req) { r.Title = "" }, ErrInvalidTitle),
			testutil.Mutation("invalid og image URL fails", func(r *req) { r.OgImageURL = testutil.Ptr("") }, ErrInvalidOgImageURL),
			testutil.Mutation("invalid body fails", func(r *req) { r.Body = "" }, ErrInvalidBody),
			testutil.Mutation("invalid description fails", func(r *req) { r.Description = testutil.Ptr("") }, ErrInvalidDescription),
		)
	})
}

func TestUpdateArticleRequestFieldValidators(t *testing.T) {
	type req = UpdateArticleRequest

	Convey("UpdateArticleRequest field validators", t, func() {
		testutil.RunFieldSpecs(
			testutil.Field("id", func(r *req, v *string) { r.ID = *v }, (*req).validateID, []testutil.FieldCase[string]{
				testutil.Case("valid ID", testutil.Ptr("b3f1c9e2-6a4d-4f2e-9c1a-2d5e7f8a9b0c"), nil),
				testutil.Case("empty ID", testutil.Ptr(""), ErrInvalidArticleID),
				testutil.Case("malformed (non-UUID) ID", testutil.Ptr("article-id"), ErrInvalidArticleID),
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
			testutil.Field("seo title", func(r *req, v *string) { r.SeoTitle = v }, (*req).validateSeoTitle, testutil.UpdateTextCases(70, ErrInvalidSeoTitle)),
			testutil.Field("seo description", func(r *req, v *string) { r.SeoDescription = v }, (*req).validateSeoDescription, testutil.UpdateTextCases(160, ErrInvalidSeoDescription)),
			testutil.Field("og image URL", func(r *req, v *string) { r.OgImageURL = v }, (*req).validateOgImageURL, testutil.UpdateURLCases("og.png", ErrInvalidOgImageURL)),
			testutil.Field("body", func(r *req, v *string) { r.Body = v }, (*req).validateBody, testutil.UpdateTextCases(10000, ErrInvalidBody)),
			testutil.Field("description", func(r *req, v *string) { r.Description = v }, (*req).validateDescription, []testutil.FieldCase[string]{
				testutil.Case[string]("nil is valid", nil, nil),
				testutil.Case("empty is invalid", testutil.Ptr(""), ErrInvalidDescription),
				testutil.Case("valid description", testutil.Ptr("description"), nil),
			}),
		)
	})
}

func TestUpdateArticleRequestValidate(t *testing.T) {
	type req = UpdateArticleRequest
	valid := func() req { return req{ID: "b3f1c9e2-6a4d-4f2e-9c1a-2d5e7f8a9b0c"} }
	empty := func() *string { return testutil.Ptr("") }

	Convey("UpdateArticleRequest.Validate", t, func() {
		testutil.RunMutations(valid, (*req).Validate,
			testutil.Unchanged[req]("all nil fields except ID is valid"),
			testutil.Mutation("missing ID fails", func(r *req) { r.ID = "" }, ErrInvalidArticleID),
			testutil.Mutation("malformed (non-UUID) ID fails", func(r *req) { r.ID = "article-id" }, ErrInvalidArticleID),
			testutil.Mutation("invalid slug fails", func(r *req) { r.Slug = empty() }, ErrInvalidSlug),
			testutil.Mutation("invalid title fails", func(r *req) { r.Title = testutil.Ptr("  ") }, ErrInvalidTitle),
			testutil.Mutation("invalid seo title fails", func(r *req) { r.SeoTitle = empty() }, ErrInvalidSeoTitle),
			testutil.Mutation("invalid seo description fails", func(r *req) { r.SeoDescription = empty() }, ErrInvalidSeoDescription),
			testutil.Mutation("invalid og image URL fails", func(r *req) { r.OgImageURL = empty() }, ErrInvalidOgImageURL),
			testutil.Mutation("invalid body fails", func(r *req) { r.Body = empty() }, ErrInvalidBody),
			testutil.Mutation("invalid description fails", func(r *req) { r.Description = empty() }, ErrInvalidDescription),
		)
	})
}

func TestUpdateArticleRequestApplyNilFields(t *testing.T) {
	Convey("UpdateArticleRequest.Apply: nil fields leave Article unchanged", t, func() {
		item := Article{
			ID:          "article-id",
			Slug:        "old-slug",
			Title:       "Old Title",
			IsIndexable: true,
		}
		req := UpdateArticleRequest{ID: "article-id"}
		req.Apply(&item)

		So(item.Slug, ShouldEqual, "old-slug")
		So(item.Title, ShouldEqual, "Old Title")
		So(item.IsIndexable, ShouldBeTrue)
	})
}

func TestUpdateArticleRequestApplyNonNilFields(t *testing.T) {
	Convey("UpdateArticleRequest.Apply: non-nil fields overwrite Article fields", t, func() {
		item := Article{
			ID:             "article-id",
			Slug:           "old-slug",
			Title:          "Old Title",
			Description:    nil,
			Body:           "",
			SeoTitle:       nil,
			SeoDescription: nil,
			OgImageURL:     nil,
			IsIndexable:    false,
		}

		newSlug := "new-slug"
		newTitle := "New Title"
		newDescription := "New Description"
		newBody := "New body"
		newSeoTitle := "New SEO Title"
		newSeoDescription := "New SEO Description"
		newOgImageURL := "https://example.com/og.png"
		newIsIndexable := true

		req := UpdateArticleRequest{
			ID:             "article-id",
			Slug:           &newSlug,
			Title:          &newTitle,
			Description:    &newDescription,
			Body:           &newBody,
			SeoTitle:       &newSeoTitle,
			SeoDescription: &newSeoDescription,
			OgImageURL:     &newOgImageURL,
			IsIndexable:    &newIsIndexable,
		}
		req.Apply(&item)

		So(item.Slug, ShouldEqual, newSlug)
		So(item.Title, ShouldEqual, newTitle)
		So(item.Description, ShouldEqual, &newDescription)
		So(item.Body, ShouldEqual, newBody)
		So(item.SeoTitle, ShouldEqual, &newSeoTitle)
		So(item.SeoDescription, ShouldEqual, &newSeoDescription)
		So(item.OgImageURL, ShouldEqual, &newOgImageURL)
		So(item.IsIndexable, ShouldBeTrue)
	})
}
