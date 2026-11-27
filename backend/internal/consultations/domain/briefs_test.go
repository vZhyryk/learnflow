package consultationsdomain_test

import (
	"strings"
	"testing"

	. "github.com/smartystreets/goconvey/convey"

	consultationsdomain "learnflow_backend/internal/consultations/domain"
)

const userID1 = "33333333-3333-4333-8333-333333333333"

func TestBriefGoalIsValid(t *testing.T) {
	Convey("Given brief goals", t, func() {
		Convey("When the goal is known", func() {
			So(consultationsdomain.CheckPartnerBriefGoal.IsValid(), ShouldBeTrue)
		})

		Convey("When the goal is unknown", func() {
			So(consultationsdomain.BriefGoal("other").IsValid(), ShouldBeFalse)
			So(consultationsdomain.BriefGoal("").IsValid(), ShouldBeFalse)
		})
	})
}

const briefID1 = "55555555-5555-4555-8555-555555555555"

// validBriefContent is a goal type, goal and context that pass validation.
func validBriefContent() (goalType consultationsdomain.BriefGoal, goal, briefContext string) {
	return consultationsdomain.AnalyzeSituationBriefGoal,
		strings.Repeat("g", consultationsdomain.MinBriefGoalLength),
		strings.Repeat("c", consultationsdomain.MinBriefContextLength)
}

// assertBriefContentValidation checks the goal type, goal and context rules shared by every request that carries a brief.
func assertBriefContentValidation(validate func(goalType consultationsdomain.BriefGoal, goal, briefContext string) error) {
	Convey("When the goal type is unknown", func() {
		_, goal, briefContext := validBriefContent()

		So(validate("other", goal, briefContext), ShouldEqual, consultationsdomain.ErrInvalidGoalType)
	})

	Convey("When the goal is out of range", func() {
		goalType, _, briefContext := validBriefContent()

		So(validate(goalType, strings.Repeat("g", consultationsdomain.MinBriefGoalLength-1), briefContext), ShouldEqual, consultationsdomain.ErrInvalidGoal)
		So(validate(goalType, strings.Repeat("g", consultationsdomain.MaxBriefGoalLength+1), briefContext), ShouldEqual, consultationsdomain.ErrInvalidGoal)
		So(validate(goalType, strings.Repeat("g", consultationsdomain.MaxBriefGoalLength), briefContext), ShouldBeNil)
	})

	Convey("When the context is out of range", func() {
		goalType, goal, _ := validBriefContent()

		So(validate(goalType, goal, strings.Repeat("c", consultationsdomain.MinBriefContextLength-1)), ShouldEqual, consultationsdomain.ErrInvalidContext)
		So(validate(goalType, goal, strings.Repeat("c", consultationsdomain.MaxBriefContextLength+1)), ShouldEqual, consultationsdomain.ErrInvalidContext)
		So(validate(goalType, goal, strings.Repeat("c", consultationsdomain.MaxBriefContextLength)), ShouldBeNil)
	})
}

func validUpdateBriefRequest() *consultationsdomain.UpdateBriefContextRequest {
	goalType, goal, briefContext := validBriefContent()

	return &consultationsdomain.UpdateBriefContextRequest{
		BriefID: briefID1, UserID: userID1, GoalType: goalType, Goal: goal, Context: briefContext,
	}
}

func TestUpdateBriefContextRequestValidate(t *testing.T) {
	Convey("Given an update brief context request", t, func() {
		Convey("When it is valid", func() {
			So(validUpdateBriefRequest().Validate(), ShouldBeNil)
		})

		Convey("When the brief ID is invalid", func() {
			req := validUpdateBriefRequest()
			req.BriefID = "x"

			So(req.Validate(), ShouldEqual, consultationsdomain.ErrInvalidBriefID)
		})

		Convey("When the user ID is invalid", func() {
			req := validUpdateBriefRequest()
			req.UserID = ""

			So(req.Validate(), ShouldEqual, consultationsdomain.ErrInvalidUserID)
		})

		assertBriefContentValidation(func(goalType consultationsdomain.BriefGoal, goal, briefContext string) error {
			req := validUpdateBriefRequest()
			req.GoalType, req.Goal, req.Context = goalType, goal, briefContext

			return req.Validate()
		})

		Convey("When the text has surrounding whitespace", func() {
			req := validUpdateBriefRequest()
			req.Goal = " " + req.Goal + " "
			req.Normalize()

			So(req.Goal, ShouldEqual, strings.Repeat("g", consultationsdomain.MinBriefGoalLength))
		})
	})
}

func TestAddBriefNotesRequestValidate(t *testing.T) {
	Convey("Given an add brief notes request", t, func() {
		valid := func() *consultationsdomain.AddBriefNotesRequest {
			return &consultationsdomain.AddBriefNotesRequest{BriefID: briefID1, AdminUserID: userID1, ReviewNotes: "call back first"}
		}

		Convey("When it is valid", func() {
			So(valid().Validate(), ShouldBeNil)
		})

		Convey("When the notes are on the length limit", func() {
			req := valid()
			req.ReviewNotes = strings.Repeat("n", consultationsdomain.MaxBriefNotesLength)

			So(req.Validate(), ShouldBeNil)
		})

		Convey("When the brief ID is invalid", func() {
			req := valid()
			req.BriefID = "x"

			So(req.Validate(), ShouldEqual, consultationsdomain.ErrInvalidBriefID)
		})

		Convey("When the admin ID is invalid", func() {
			req := valid()
			req.AdminUserID = "x"

			So(req.Validate(), ShouldEqual, consultationsdomain.ErrInvalidUserID)
		})

		Convey("When the notes are blank or too long", func() {
			for _, notes := range []string{"", "   ", strings.Repeat("n", consultationsdomain.MaxBriefNotesLength+1)} {
				req := valid()
				req.ReviewNotes = notes

				So(req.Validate(), ShouldEqual, consultationsdomain.ErrInvalidReviewNotes)
			}
		})
	})
}

func TestBriefGoalLabel(t *testing.T) {
	Convey("BriefGoal.Label", t, func() {
		Convey("every known goal has readable text", func() {
			for _, goal := range []consultationsdomain.BriefGoal{
				consultationsdomain.BringPartnerBackBriefGoal, consultationsdomain.RecoverAfterBreakupBriefGoal, consultationsdomain.ImproveGoodRelationshipBriefGoal,
				consultationsdomain.RecoverProblematicRelationshipBriefGoal, consultationsdomain.ImproveMeetingSkillsBriefGoal, consultationsdomain.FindGoodPartnerSkillsBriefGoal,
				consultationsdomain.AnalyzeSituationBriefGoal, consultationsdomain.CheckPartnerBriefGoal,
			} {
				So(goal.Label(), ShouldNotEqual, string(goal))
				So(goal.Label(), ShouldNotBeEmpty)
			}
		})

		Convey("an unknown goal is returned as is", func() {
			So(consultationsdomain.BriefGoal("something_new").Label(), ShouldEqual, "something_new")
		})
	})
}
