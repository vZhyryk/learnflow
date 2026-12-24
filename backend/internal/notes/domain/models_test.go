package notesdomain

import (
	"errors"
	"learnflow_backend/internal/shared/testutil"
	"strings"
	"testing"

	. "github.com/smartystreets/goconvey/convey"
)

const (
	validUserID     = "11111111-1111-1111-1111-111111111111"
	validNoteID     = "22222222-2222-2222-2222-222222222222"
	validResourceID = "33333333-3333-3333-3333-333333333333"
)

func validCreateRequest() CreateNotesRequest {
	return CreateNotesRequest{UserID: validUserID, Title: "title", Body: "body"}
}

func TestCreateNotesRequestValidate(t *testing.T) {
	Convey("CreateNotesRequest.Validate", t, func() {
		Convey("A personal note with only the required fields is valid", func() {
			req := validCreateRequest()
			So(req.Validate(), ShouldBeNil)
		})

		Convey("A note linked to a course or a content item is valid", func() {
			for _, resourceType := range []ResourceType{CourseResourceType, ContentResourceType} {
				req := validCreateRequest()
				req.ResourceType, req.ResourceID = testutil.Ptr(resourceType), testutil.Ptr(validResourceID)
				So(req.Validate(), ShouldBeNil)
			}
		})
	})
}

func TestCreateNotesRequestInvalid(t *testing.T) {
	linked := func(resourceType ResourceType, resourceID string) CreateNotesRequest {
		return CreateNotesRequest{UserID: validUserID, Title: "title", Body: "body", ResourceType: &resourceType, ResourceID: &resourceID}
	}

	cases := []struct {
		name string
		req  CreateNotesRequest
		want error
	}{
		{"empty title", CreateNotesRequest{UserID: validUserID, Title: "", Body: "body"}, ErrInvalidTitle},
		{"blank title", CreateNotesRequest{UserID: validUserID, Title: "   ", Body: "body"}, ErrInvalidTitle},
		{"title over 300 runes", CreateNotesRequest{UserID: validUserID, Title: strings.Repeat("a", 301), Body: "body"}, ErrInvalidTitle},
		{"empty body", CreateNotesRequest{UserID: validUserID, Title: "title", Body: ""}, ErrInvalidBody},
		{"body over 10000 runes", CreateNotesRequest{UserID: validUserID, Title: "title", Body: strings.Repeat("a", 10001)}, ErrInvalidBody},
		{"empty description", CreateNotesRequest{UserID: validUserID, Title: "title", Body: "body", Description: testutil.Ptr("")}, ErrInvalidDescription},
		{"description over 10000 runes", CreateNotesRequest{UserID: validUserID, Title: "title", Body: "body", Description: testutil.Ptr(strings.Repeat("a", 10001))}, ErrInvalidDescription},
		{"unknown resource type", linked("video", validResourceID), ErrInvalidResourceType},
		{"resource id not a UUID", linked(CourseResourceType, "nope"), ErrInvalidResourceID},
		{"resource type without id", CreateNotesRequest{UserID: validUserID, Title: "title", Body: "body", ResourceType: testutil.Ptr(CourseResourceType)}, ErrResourceDataMisMatch},
		{"resource id without type", CreateNotesRequest{UserID: validUserID, Title: "title", Body: "body", ResourceID: testutil.Ptr(validResourceID)}, ErrResourceDataMisMatch},
		{"missing user id", CreateNotesRequest{Title: "title", Body: "body"}, ErrInvalidUserID},
		{"user id not a UUID", CreateNotesRequest{UserID: "nope", Title: "title", Body: "body"}, ErrInvalidUserID},
	}

	for _, tc := range cases {
		Convey("CreateNotesRequest.Validate rejects a request with an "+tc.name, t, func() {
			So(errors.Is(tc.req.Validate(), tc.want), ShouldBeTrue)
		})
	}
}

func TestUpdateNotesRequestValidate(t *testing.T) {
	Convey("UpdateNotesRequest.Validate", t, func() {
		valid := func() UpdateNotesRequest { return UpdateNotesRequest{ID: validNoteID, UserID: validUserID} }

		Convey("A request that changes nothing is valid", func() {
			req := valid()
			So(req.Validate(), ShouldBeNil)
		})

		Convey("A request with valid fields is valid", func() {
			req := valid()
			req.Title, req.Description, req.Body = testutil.Ptr("new"), testutil.Ptr("desc"), testutil.Ptr("body")
			So(req.Validate(), ShouldBeNil)
		})

		cases := []struct {
			name   string
			mutate func(*UpdateNotesRequest)
			want   error
		}{
			{"blank title", func(r *UpdateNotesRequest) { r.Title = testutil.Ptr(" ") }, ErrInvalidTitle},
			{"empty body", func(r *UpdateNotesRequest) { r.Body = testutil.Ptr("") }, ErrInvalidBody},
			{"body over 10000 runes", func(r *UpdateNotesRequest) { r.Body = testutil.Ptr(strings.Repeat("a", 10001)) }, ErrInvalidBody},
			{"empty description", func(r *UpdateNotesRequest) { r.Description = testutil.Ptr("") }, ErrInvalidDescription},
			{"missing user id", func(r *UpdateNotesRequest) { r.UserID = "" }, ErrInvalidUserID},
			{"note id not a UUID", func(r *UpdateNotesRequest) { r.ID = "nope" }, ErrNoteNotFound},
		}
		for _, tc := range cases {
			Convey("When the request has an "+tc.name+", it is rejected", func() {
				req := valid()
				tc.mutate(&req)

				So(errors.Is(req.Validate(), tc.want), ShouldBeTrue)
			})
		}
	})
}

func TestUpdateNotesRequestApply(t *testing.T) {
	Convey("UpdateNotesRequest.Apply", t, func() {
		oldDescription := "old description"
		note := &UserNotes{Title: "old", Description: &oldDescription, Body: "old body"}

		Convey("When no field is provided, the note is unchanged", func() {
			req := UpdateNotesRequest{}
			req.Apply(note)

			So(note.Title, ShouldEqual, "old")
			So(*note.Description, ShouldEqual, "old description")
			So(note.Body, ShouldEqual, "old body")
		})

		Convey("When fields are provided, only those are copied", func() {
			req := UpdateNotesRequest{Title: testutil.Ptr("new"), Body: testutil.Ptr("new body")}
			req.Apply(note)

			So(note.Title, ShouldEqual, "new")
			So(note.Body, ShouldEqual, "new body")
			So(*note.Description, ShouldEqual, "old description")
		})
	})
}

func TestValidateSearch(t *testing.T) {
	Convey("Given a search filter", t, func() {
		Convey("An empty filter is valid", func() {
			So(ValidateSearch(""), ShouldBeNil)
		})

		Convey("A filter of exactly MaxSearchLength characters is valid, counted in characters not bytes", func() {
			So(ValidateSearch(strings.Repeat("я", MaxSearchLength)), ShouldBeNil)
		})

		Convey("A filter longer than MaxSearchLength characters is rejected", func() {
			err := ValidateSearch(strings.Repeat("я", MaxSearchLength+1))

			So(errors.Is(err, ErrInvalidSearch), ShouldBeTrue)
		})
	})
}
