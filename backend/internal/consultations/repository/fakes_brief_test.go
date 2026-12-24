package consultationsrepository

import (
	"time"

	consultationsdomain "learnflow_backend/internal/consultations/domain"
	"learnflow_backend/internal/shared/testutil"
)

func fakeBrief() *consultationsdomain.Brief {
	notes := "prepare questions"
	now := time.Date(2026, 10, 15, 12, 0, 0, 0, time.UTC)

	return &consultationsdomain.Brief{
		ID:          "brief-1",
		UserID:      "user-1",
		SlotID:      "slot-1",
		GoalType:    consultationsdomain.AnalyzeSituationBriefGoal,
		Goal:        "understand what went wrong",
		Context:     "long context",
		ReviewNotes: &notes,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
}

// fakeBriefScan simulates row.Scan in the column order of briefColumns, matching scanBrief.
func fakeBriefScan(brief *consultationsdomain.Brief) func(dest ...any) error {
	return func(dest ...any) error {
		*testutil.CastStr(dest[0], 0) = brief.ID
		*testutil.CastStr(dest[1], 1) = brief.UserID
		*testutil.CastStr(dest[2], 2) = brief.SlotID
		*testutil.CastEnum[consultationsdomain.BriefGoal](dest[3], 3) = brief.GoalType
		*testutil.CastStr(dest[4], 4) = brief.Goal
		*testutil.CastStr(dest[5], 5) = brief.Context
		*testutil.CastPtrStr(dest[6], 6) = brief.ReviewNotes
		*testutil.CastTime(dest[7], 7) = brief.CreatedAt
		*testutil.CastTime(dest[8], 8) = brief.UpdatedAt

		return nil
	}
}
