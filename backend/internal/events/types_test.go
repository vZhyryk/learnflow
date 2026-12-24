package events

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"testing"
	"time"

	. "github.com/smartystreets/goconvey/convey"
)

func TestIsKnownEventType(t *testing.T) {
	Convey("IsKnownEventType", t, func() {
		Convey("returns true for known event types", func() {
			So(IsKnownEventType(EventUserRegistered), ShouldBeTrue)
			So(IsKnownEventType(EventEmailChange), ShouldBeTrue)
			So(IsKnownEventType(EventAccountRecovery), ShouldBeTrue)
			So(IsKnownEventType(EventPasswordReset), ShouldBeTrue)
			So(IsKnownEventType(EventBookingChangedRescheduled), ShouldBeTrue)
			So(IsKnownEventType(EventBookingAdminRescheduled), ShouldBeTrue)
			So(IsKnownEventType(EventBookingUserRescheduled), ShouldBeTrue)
			So(IsKnownEventType(EventBookingAdminCreated), ShouldBeTrue)
			So(IsKnownEventType(EventBookingUserCreated), ShouldBeTrue)
			So(IsKnownEventType(EventBookingAdminCancelled), ShouldBeTrue)
			So(IsKnownEventType(EventBookingUserCancelled), ShouldBeTrue)
			So(IsKnownEventType(EventBookingAdminReminder), ShouldBeTrue)
			So(IsKnownEventType(EventBookingUserReminder), ShouldBeTrue)
			So(IsKnownEventType(EventFailedJobDigest), ShouldBeTrue)
			So(IsKnownEventType(EventFailedJobCritical), ShouldBeTrue)
			So(IsKnownEventType(EventPaymentCompleted), ShouldBeTrue)
			So(IsKnownEventType(EventRegistrationAttemptOnExistingEmail), ShouldBeTrue)
		})

		Convey("returns false for unknown event types", func() {
			So(IsKnownEventType("unknown.event"), ShouldBeFalse)
		})
	})
}

// eventTypeValue returns the string value of a const spec declared with the EventType type.
func eventTypeValue(spec ast.Spec) (EventType, bool) {
	value, isValue := spec.(*ast.ValueSpec)
	if !isValue || value.Type == nil || len(value.Values) != 1 {
		return "", false
	}

	typeIdent, isIdent := value.Type.(*ast.Ident)
	if !isIdent || typeIdent.Name != "EventType" {
		return "", false
	}

	lit, isLit := value.Values[0].(*ast.BasicLit)
	if !isLit {
		return "", false
	}

	unquoted, err := strconv.Unquote(lit.Value)
	if err != nil {
		return "", false
	}

	return EventType(unquoted), true
}

// declaredEventTypes parses types.go and returns every constant declared with the EventType type.
func declaredEventTypes(t *testing.T) []EventType {
	t.Helper()

	file, err := parser.ParseFile(token.NewFileSet(), "types.go", nil, 0)
	if err != nil {
		t.Fatalf("parse types.go: %v", err)
	}

	var declared []EventType
	for _, decl := range file.Decls {
		gen, isGen := decl.(*ast.GenDecl)
		if !isGen || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			if eventType, ok := eventTypeValue(spec); ok {
				declared = append(declared, eventType)
			}
		}
	}

	return declared
}

func TestEveryDeclaredEventTypeIsKnown(t *testing.T) {
	Convey("Given every EventType constant declared in types.go", t, func() {
		declared := declaredEventTypes(t)

		So(len(declared), ShouldBeGreaterThan, 10)
		for _, eventType := range declared {
			Convey(string(eventType)+" is registered in IsKnownEventType", func() {
				So(IsKnownEventType(eventType), ShouldBeTrue)
			})
		}
	})
}

func TestKnownEventTypes(t *testing.T) {
	Convey("Given the registered event types", t, func() {
		known := KnownEventTypes()

		Convey("They are unique and every one is known", func() {
			seen := map[EventType]bool{}
			for _, eventType := range known {
				So(seen[eventType], ShouldBeFalse)
				So(IsKnownEventType(eventType), ShouldBeTrue)
				seen[eventType] = true
			}
		})

		Convey("The returned list is a copy, so a caller cannot change the registry", func() {
			known[0] = "tampered"

			So(IsKnownEventType("tampered"), ShouldBeFalse)
			So(KnownEventTypes()[0], ShouldNotEqual, EventType("tampered"))
		})
	})
}

func TestTokenPayloadIdempotencyKeyHidesRawToken(t *testing.T) {
	Convey("TokenPayload.GetIdempotencyKey", t, func() {
		p := TokenPayload{UserID: "user-123", RawToken: "super-secret-token"}

		key := p.GetIdempotencyKey()

		So(key, ShouldHaveLength, 2)
		So(key[0], ShouldEqual, "user-123")
		So(key[1], ShouldHaveLength, 64)
		So(key[1], ShouldNotContainSubstring, "super-secret-token")
		So(TokenPayload{UserID: "user-123", RawToken: "super-secret-token"}.GetIdempotencyKey(), ShouldResemble, key)
		So(TokenPayload{UserID: "user-123", RawToken: "another-token"}.GetIdempotencyKey(), ShouldNotResemble, key)
	})
}

func TestRescheduleIdempotencyKeys(t *testing.T) {
	Convey("Given the three reschedule payloads", t, func() {
		keys := func(rescheduledAt string) map[string][]string {
			return map[string][]string{
				"admin":   BookingRescheduleAdminPayload{BookingID: "b-1", RescheduledAt: rescheduledAt}.GetIdempotencyKey(),
				"user":    BookingRescheduleUserPayload{BookingID: "b-1", RescheduledAt: rescheduledAt}.GetIdempotencyKey(),
				"changed": BookingRescheduleChangedPayload{BookingID: "b-1", RescheduledAt: rescheduledAt}.GetIdempotencyKey(),
			}
		}
		first, second := keys("2031-05-01T10:00:00Z"), keys("2031-05-01T11:00:00Z")

		Convey("Two reschedules of the same booking get different keys, so the second one is not skipped as a duplicate", func() {
			for kind := range first {
				So(first[kind], ShouldNotResemble, second[kind])
			}
		})

		Convey("The same reschedule keeps the same key, so a replay is still deduplicated", func() {
			So(keys("2031-05-01T10:00:00Z"), ShouldResemble, first)
		})
	})
}

func validReminderPayload() BookingReminderPayload {
	return BookingReminderPayload{
		RecipientID: "u-1", BookingID: "b-1", ConsultantName: "Anna", ClientName: "Bob", Start: "2031-05-01 10:00 (Europe/Warsaw)",
		Duration: "01:00", HoursBefore: 24, Email: "bob@example.com",
	}
}

func TestBookingReminderIdempotencyKey(t *testing.T) {
	Convey("Given a booking reminder", t, func() {
		base := validReminderPayload()
		key := base.GetIdempotencyKey()

		Convey("Each reminder of a booking, recipient and start time gets its own key", func() {
			for _, change := range []func(*BookingReminderPayload){
				func(p *BookingReminderPayload) { p.HoursBefore = 3 },
				func(p *BookingReminderPayload) { p.RecipientID = "u-2" },
				func(p *BookingReminderPayload) { p.Start = "2031-05-02 10:00 (Europe/Warsaw)" },
			} {
				p := base
				change(&p)

				So(p.GetIdempotencyKey(), ShouldNotResemble, key)
			}
		})

		Convey("The same reminder keeps its key, so a replay is still deduplicated", func() {
			So(validReminderPayload().GetIdempotencyKey(), ShouldResemble, key)
		})
	})
}

func TestBookingReminderPayloadFields(t *testing.T) {
	Convey("Given a booking reminder", t, func() {
		Convey("A complete payload has no missing required field", func() {
			for _, field := range validReminderPayload().RequiredFields() {
				So(field.IsValid(), ShouldBeTrue)
			}
		})

		Convey("An empty payload misses every required field", func() {
			for _, field := range (BookingReminderPayload{}).RequiredFields() {
				So(field.IsValid(), ShouldBeFalse)
			}
		})

		Convey("The notification keeps only the booking id", func() {
			So(validReminderPayload().NotificationData(), ShouldResemble, map[string]any{"booking_id": "b-1"})
			So(validReminderPayload().GetEmail(), ShouldEqual, "bob@example.com")
		})
	})
}

func TestFailedJobAlertPayloads(t *testing.T) {
	digest := FailedJobDigestPayload{RecipientID: "a-1", AdminName: "Anna", Email: "a@example.com", BatchID: "2031-05-01T10:30:00Z", Total: 3, Summary: "x: 3"}
	critical := FailedJobCriticalPayload{RecipientID: "a-1", AdminName: "Anna", Email: "a@example.com", Reason: "worker_panic", Detail: "worker w panicked", OccurredAt: "2031-05-01T10:30:00Z"}

	Convey("Given the failed-job alert payloads", t, func() {
		Convey("A digest key is one per admin and batch", func() {
			other := digest
			other.BatchID = "2031-05-01T13:30:00Z"

			So(digest.GetIdempotencyKey(), ShouldResemble, []string{"a-1", "2031-05-01T10:30:00Z"})
			So(other.GetIdempotencyKey(), ShouldNotResemble, digest.GetIdempotencyKey())
		})

		Convey("A critical alert key changes with the reason, the detail and the time", func() {
			for _, change := range []func(*FailedJobCriticalPayload){
				func(p *FailedJobCriticalPayload) { p.Reason = "failure_burst" },
				func(p *FailedJobCriticalPayload) { p.Detail = "worker x panicked" },
				func(p *FailedJobCriticalPayload) { p.OccurredAt = "2031-05-01T10:45:00Z" },
			} {
				p := critical
				change(&p)

				So(p.GetIdempotencyKey(), ShouldNotResemble, critical.GetIdempotencyKey())
			}
		})

		Convey("Complete payloads have no missing field and empty ones miss every one", func() {
			for _, field := range append(digest.RequiredFields(), critical.RequiredFields()...) {
				So(field.IsValid(), ShouldBeTrue)
			}
			for _, field := range append((FailedJobDigestPayload{}).RequiredFields(), (FailedJobCriticalPayload{}).RequiredFields()...) {
				So(field.IsValid(), ShouldBeFalse)
			}
		})

		Convey("The notification keeps no addresses, names or error texts", func() {
			So(digest.NotificationData(), ShouldResemble, map[string]any{"batch_id": "2031-05-01T10:30:00Z", "total": 3})
			So(critical.NotificationData(), ShouldResemble, map[string]any{"reason": "worker_panic"})
			So(digest.GetEmail(), ShouldEqual, "a@example.com")
			So(critical.GetEmail(), ShouldEqual, "a@example.com")
		})
	})
}

func TestTokenPayloadRedacted(t *testing.T) {
	Convey("Given a token payload", t, func() {
		p := TokenPayload{UserID: "user-1", Email: "u@example.com", RawToken: "super-secret-token", UserName: "John", ExpiresAt: time.Date(2031, 5, 1, 10, 0, 0, 0, time.UTC)}

		Convey("The redacted form keeps the user and the token hash but not the token, the email or the name", func() {
			data, err := json.Marshal(p.Redacted())

			So(err, ShouldBeNil)
			So(string(data), ShouldContainSubstring, `"user_id":"user-1"`)
			So(string(data), ShouldContainSubstring, `"token_sha256"`)
			So(string(data), ShouldNotContainSubstring, "super-secret-token")
			So(string(data), ShouldNotContainSubstring, "u@example.com")
			So(string(data), ShouldNotContainSubstring, "John")
		})
	})
}
