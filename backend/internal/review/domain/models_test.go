package reviewdomain

import (
	"strconv"
	"strings"
	"testing"

	"learnflow_backend/internal/shared/testutil"

	. "github.com/smartystreets/goconvey/convey"
)

const validUUID = "b3f1c9e2-6a4d-4f2e-9c1a-2d5e7f8a9b0c"

// createReviewMutations covers the rules every create request shares; setID sets the course, content item or article id.
func createReviewMutations[R any](idErr error, setID, setUser func(*R, string), setRating func(*R, int), setComment func(*R, *string)) []testutil.MutationCase[R] {
	cases := []testutil.MutationCase[R]{
		testutil.Unchanged[R]("all fields valid"),
		testutil.Mutation("a nil comment passes", func(r *R) { setComment(r, nil) }, nil),
		testutil.Mutation("several invalid fields: the id is reported first", func(r *R) { setID(r, ""); setUser(r, ""); setRating(r, 0) }, idErr),
	}
	for _, id := range []string{"", "not-a-uuid"} {
		cases = append(cases,
			testutil.Mutation("invalid id ("+id+") fails", func(r *R) { setID(r, id) }, idErr),
			testutil.Mutation("invalid user id ("+id+") fails", func(r *R) { setUser(r, id) }, ErrInvalidUserID),
		)
	}
	for _, rating := range []int{-1, 0, 6, 100} {
		cases = append(cases, testutil.Mutation("rating "+strconv.Itoa(rating)+" fails", func(r *R) { setRating(r, rating) }, ErrInvalidRating))
	}
	for _, rating := range []int{1, 5} {
		cases = append(cases, testutil.Mutation("boundary rating "+strconv.Itoa(rating)+" passes", func(r *R) { setRating(r, rating) }, nil))
	}

	return append(cases, commentMutations(setComment)...)
}

// updateReviewMutations covers the rules every update request shares.
func updateReviewMutations[R any](setID func(*R, string), setRating func(*R, *int), setComment func(*R, *string)) []testutil.MutationCase[R] {
	cases := []testutil.MutationCase[R]{
		testutil.Unchanged[R]("all fields valid"),
		testutil.Mutation("nil rating and comment pass", func(r *R) { setRating(r, nil); setComment(r, nil) }, nil),
	}
	for _, id := range []string{"", "not-a-uuid"} {
		cases = append(cases, testutil.Mutation("invalid review id ("+id+") fails", func(r *R) { setID(r, id) }, ErrInvalidReviewID))
	}
	for _, rating := range []int{-1, 0, 6, 100} {
		cases = append(cases, testutil.Mutation("rating "+strconv.Itoa(rating)+" fails", func(r *R) { setRating(r, testutil.Ptr(rating)) }, ErrInvalidRating))
	}
	for _, rating := range []int{1, 5} {
		cases = append(cases, testutil.Mutation("boundary rating "+strconv.Itoa(rating)+" passes", func(r *R) { setRating(r, testutil.Ptr(rating)) }, nil))
	}

	return append(cases, commentMutations(setComment)...)
}

func commentMutations[R any](setComment func(*R, *string)) []testutil.MutationCase[R] {
	var cases []testutil.MutationCase[R]
	for _, blank := range []string{"", "   ", "\n\t"} {
		cases = append(cases, testutil.Mutation("blank comment "+strconv.Quote(blank)+" fails", func(r *R) { setComment(r, testutil.Ptr(blank)) }, ErrInvalidComment))
	}

	return append(cases,
		testutil.Mutation("2001 characters fail (counted in characters, not bytes)", func(r *R) { setComment(r, testutil.Ptr(strings.Repeat("я", 2001))) }, ErrInvalidComment),
		testutil.Mutation("2000 characters pass", func(r *R) { setComment(r, testutil.Ptr(strings.Repeat("я", 2000))) }, nil),
	)
}

func validCreateCourseReviewRequest() CreateCourseReviewRequest {
	return CreateCourseReviewRequest{CourseID: validUUID, UserID: validUUID, Rating: 5, Comment: testutil.Ptr("comment")}
}

func validCreateContentReviewRequest() CreateContentReviewRequest {
	return CreateContentReviewRequest{ContentID: validUUID, UserID: validUUID, Rating: 5, Comment: testutil.Ptr("comment")}
}

func validCreateArticleReviewRequest() CreateArticleReviewRequest {
	return CreateArticleReviewRequest{ArticleID: validUUID, UserID: validUUID, Rating: 5, Comment: testutil.Ptr("comment")}
}

func validUpdateCourseReviewRequest() UpdateCourseReviewRequest {
	return UpdateCourseReviewRequest{ReviewID: validUUID, UserID: validUUID, Rating: testutil.Ptr(5), Comment: testutil.Ptr("comment")}
}

func validUpdateContentReviewRequest() UpdateContentReviewRequest {
	return UpdateContentReviewRequest{ReviewID: validUUID, UserID: validUUID, Rating: testutil.Ptr(5), Comment: testutil.Ptr("comment")}
}

func validUpdateArticleReviewRequest() UpdateArticleReviewRequest {
	return UpdateArticleReviewRequest{ReviewID: validUUID, UserID: validUUID, Rating: testutil.Ptr(5), Comment: testutil.Ptr("comment")}
}

func TestCreateCourseReviewRequestValidate(t *testing.T) {
	type req = CreateCourseReviewRequest

	Convey("CreateCourseReviewRequest.Validate", t, func() {
		testutil.RunMutations(validCreateCourseReviewRequest, (*req).Validate, createReviewMutations(ErrInvalidCourseID,
			func(r *req, v string) { r.CourseID = v }, func(r *req, v string) { r.UserID = v },
			func(r *req, v int) { r.Rating = v }, func(r *req, v *string) { r.Comment = v })...)
	})
}

func TestCreateContentReviewRequestValidate(t *testing.T) {
	type req = CreateContentReviewRequest

	Convey("CreateContentReviewRequest.Validate", t, func() {
		testutil.RunMutations(validCreateContentReviewRequest, (*req).Validate, createReviewMutations(ErrInvalidContentItemID,
			func(r *req, v string) { r.ContentID = v }, func(r *req, v string) { r.UserID = v },
			func(r *req, v int) { r.Rating = v }, func(r *req, v *string) { r.Comment = v })...)
	})
}

func TestCreateArticleReviewRequestValidate(t *testing.T) {
	type req = CreateArticleReviewRequest

	Convey("CreateArticleReviewRequest.Validate", t, func() {
		testutil.RunMutations(validCreateArticleReviewRequest, (*req).Validate, createReviewMutations(ErrInvalidArticleID,
			func(r *req, v string) { r.ArticleID = v }, func(r *req, v string) { r.UserID = v },
			func(r *req, v int) { r.Rating = v }, func(r *req, v *string) { r.Comment = v })...)
	})
}

func TestUpdateCourseReviewRequestValidate(t *testing.T) {
	type req = UpdateCourseReviewRequest

	Convey("UpdateCourseReviewRequest.Validate", t, func() {
		testutil.RunMutations(validUpdateCourseReviewRequest, (*req).Validate, updateReviewMutations(
			func(r *req, v string) { r.ReviewID = v }, func(r *req, v *int) { r.Rating = v }, func(r *req, v *string) { r.Comment = v })...)
	})
}

func TestUpdateContentReviewRequestValidate(t *testing.T) {
	type req = UpdateContentReviewRequest

	Convey("UpdateContentReviewRequest.Validate", t, func() {
		testutil.RunMutations(validUpdateContentReviewRequest, (*req).Validate, updateReviewMutations(
			func(r *req, v string) { r.ReviewID = v }, func(r *req, v *int) { r.Rating = v }, func(r *req, v *string) { r.Comment = v })...)
	})
}

func TestUpdateArticleReviewRequestValidate(t *testing.T) {
	type req = UpdateArticleReviewRequest

	Convey("UpdateArticleReviewRequest.Validate", t, func() {
		testutil.RunMutations(validUpdateArticleReviewRequest, (*req).Validate, updateReviewMutations(
			func(r *req, v string) { r.ReviewID = v }, func(r *req, v *int) { r.Rating = v }, func(r *req, v *string) { r.Comment = v })...)
	})
}
