package consultationsdomain

import (
	"learnflow_backend/internal/shared/validator"
	"strings"
	"time"
	"unicode/utf8"
)

// BriefGoal is the kind of help a client asks for; it matches consultation_briefs_goal_type_check.
type BriefGoal string

// Brief goals.
const (
	BringPartnerBackBriefGoal               BriefGoal = "bring_partner_back"
	RecoverAfterBreakupBriefGoal            BriefGoal = "recover_after_breakup"
	ImproveGoodRelationshipBriefGoal        BriefGoal = "improve_good_relationship"
	RecoverProblematicRelationshipBriefGoal BriefGoal = "recover_problematic_relationship"
	ImproveMeetingSkillsBriefGoal           BriefGoal = "improve_meeting_skills"
	FindGoodPartnerSkillsBriefGoal          BriefGoal = "find_good_partner_skills"
	AnalyzeSituationBriefGoal               BriefGoal = "analyze_situation"
	CheckPartnerBriefGoal                   BriefGoal = "check_partner"
)

var briefGoalLabels = map[BriefGoal]string{
	BringPartnerBackBriefGoal:               "Bring a partner back",
	RecoverAfterBreakupBriefGoal:            "Recover after a breakup",
	ImproveGoodRelationshipBriefGoal:        "Improve a good relationship",
	RecoverProblematicRelationshipBriefGoal: "Recover a problematic relationship",
	ImproveMeetingSkillsBriefGoal:           "Improve meeting skills",
	FindGoodPartnerSkillsBriefGoal:          "Find a good partner",
	AnalyzeSituationBriefGoal:               "Analyze the situation",
	CheckPartnerBriefGoal:                   "Check a partner",
}

// Label returns the goal as readable text for emails; an unknown goal is returned as is.
func (g BriefGoal) Label() string {
	if label, ok := briefGoalLabels[g]; ok {
		return label
	}

	return string(g)
}

// Length limits of brief text fields, in characters.
const (
	MinBriefGoalLength    = 20
	MaxBriefGoalLength    = 200
	MinBriefContextLength = 500
	MaxBriefContextLength = 5000
	MaxBriefNotesLength   = 2000
)

// Brief is a client's request for a consultation in a chosen slot.
type Brief struct {
	ID          string    `json:"id"`
	UserID      string    `json:"user_id"`
	SlotID      string    `json:"slot_id"`
	GoalType    BriefGoal `json:"goal_type"`
	Goal        string    `json:"goal"`
	Context     string    `json:"context"`
	ReviewNotes *string   `json:"review_notes"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// IsValid reports whether the goal is one of the known brief goals.
func (st BriefGoal) IsValid() bool {
	switch st {
	case
		BringPartnerBackBriefGoal,
		RecoverAfterBreakupBriefGoal,
		ImproveGoodRelationshipBriefGoal,
		RecoverProblematicRelationshipBriefGoal,
		ImproveMeetingSkillsBriefGoal,
		FindGoodPartnerSkillsBriefGoal,
		AnalyzeSituationBriefGoal,
		CheckPartnerBriefGoal:
		return true
	default:
		return false
	}
}

// UpdateBriefContextRequest changes the goal type, goal and context of a brief; BriefID comes from the path, UserID from the session.
type UpdateBriefContextRequest struct {
	BriefID  string    `json:"-"`
	UserID   string    `json:"-"`
	GoalType BriefGoal `json:"goal_type"`
	Goal     string    `json:"goal"`
	Context  string    `json:"context"`
}

// Normalize trims the goal and context, so the stored text matches what Validate measured.
func (req *UpdateBriefContextRequest) Normalize() {
	req.Goal = strings.TrimSpace(req.Goal)
	req.Context = strings.TrimSpace(req.Context)
}

// Validate checks the IDs, the goal type and the length of the goal and context.
func (req *UpdateBriefContextRequest) Validate() error {
	if !validator.IsValidUUID(req.BriefID) {
		return ErrInvalidBriefID
	}

	if !validator.IsValidUUID(req.UserID) {
		return ErrInvalidUserID
	}

	return validateBriefContent(req.GoalType, req.Goal, req.Context)
}

// Apply copies the goal type, goal and context of the request onto the brief.
func (req *UpdateBriefContextRequest) Apply(p *Brief) {
	appliers := []func(*Brief){
		req.applyGoalType,
		req.applyContext,
		req.applyGoal,
	}
	for _, apply := range appliers {
		apply(p)
	}
}

func (req *UpdateBriefContextRequest) applyGoalType(an *Brief) {
	an.GoalType = req.GoalType
}

func (req *UpdateBriefContextRequest) applyGoal(an *Brief) {
	an.Goal = req.Goal
}

func (req *UpdateBriefContextRequest) applyContext(an *Brief) {
	an.Context = req.Context
}

// AddBriefNotesRequest sets the admin's review notes on a brief; BriefID comes from the path, AdminUserID from the session.
type AddBriefNotesRequest struct {
	BriefID     string `json:"-"`
	AdminUserID string `json:"-"`
	ReviewNotes string `json:"review_notes"`
}

// Normalize trims the notes, so the stored text matches what Validate measured.
func (req *AddBriefNotesRequest) Normalize() {
	req.ReviewNotes = strings.TrimSpace(req.ReviewNotes)
}

// Validate checks the IDs and that the notes are not empty and not longer than MaxBriefNotesLength.
func (req *AddBriefNotesRequest) Validate() error {
	if !validator.IsValidUUID(req.BriefID) {
		return ErrInvalidBriefID
	}

	if !validator.IsValidUUID(req.AdminUserID) {
		return ErrInvalidUserID
	}

	length := utf8.RuneCountInString(strings.TrimSpace(req.ReviewNotes))
	if length == 0 || length > MaxBriefNotesLength {
		return ErrInvalidReviewNotes
	}
	return nil
}

func validateBriefContent(goalType BriefGoal, goal, context string) error {
	if !goalType.IsValid() {
		return ErrInvalidGoalType
	}

	goalLength := utf8.RuneCountInString(strings.TrimSpace(goal))
	if goalLength < MinBriefGoalLength || goalLength > MaxBriefGoalLength {
		return ErrInvalidGoal
	}

	contextLength := utf8.RuneCountInString(strings.TrimSpace(context))
	if contextLength < MinBriefContextLength || contextLength > MaxBriefContextLength {
		return ErrInvalidContext
	}
	return nil
}
