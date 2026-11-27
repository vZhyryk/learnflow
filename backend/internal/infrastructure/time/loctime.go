package loctime

import (
	"fmt"
	"time"
)

// FormatDurationMinutes renders a duration in minutes as "hh:mm", e.g. 90 → "01:30".
func FormatDurationMinutes(durationMinutes int) (string, error) {
	if durationMinutes < 0 {
		return "", fmt.Errorf("loctime.FormatDurationMinutes: negative duration %d", durationMinutes)
	}
	return fmt.Sprintf("%02d:%02d", durationMinutes/60, durationMinutes%60), nil
}

// FormatForEmail renders t in loc with the zone name, e.g. "2031-05-01 09:00 (Europe/Warsaw)"; a nil loc keeps t's own zone.
func FormatForEmail(t time.Time, loc *time.Location) string {
	if loc != nil {
		t = t.In(loc)
	}
	return fmt.Sprintf("%s (%s)", t.Format("2006-01-02 15:04"), t.Location())
}
