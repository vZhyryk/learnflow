package worker

import (
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/shared/testutil"
	"testing"

	. "github.com/smartystreets/goconvey/convey"
)

type emailWorkerOptOut interface {
	optOut() bool
}

type emailWorkerMeta interface {
	meta() (eventType, name string)
}

// Every email registered today is mandatory: the booking workers record notifications but never check a flag,
// and the account emails record nothing. The first opt-out worker (support chat, Phase 4.1) must update this test.
func TestNewEmailWorkersAreMandatory(t *testing.T) {
	Convey("Given every email worker returned by NewEmailWorkers", t, func() {
		workers := NewEmailWorkers(EmailDeps{QueryRunner: nil, Redis: nil, Logger: testutil.NewTestLogger(), Mailer: nil, BaseURL: testBaseURL})

		for _, w := range workers {
			o, ok := w.(emailWorkerOptOut)
			So(ok, ShouldBeTrue)

			m, ok := w.(emailWorkerMeta)
			So(ok, ShouldBeTrue)
			_, name := m.meta()
			Convey(name+" has no preference flag, so the recipient cannot turn it off", func() {
				So(o.optOut(), ShouldBeFalse)
			})
		}
	})
}

func TestNewEmailWorkersRegistration(t *testing.T) {
	Convey("Given every email worker returned by NewEmailWorkers", t, func() {
		workers := NewEmailWorkers(EmailDeps{QueryRunner: nil, Redis: nil, Logger: testutil.NewTestLogger(), Mailer: nil, BaseURL: testBaseURL})

		So(workers, ShouldHaveLength, 22)

		recording := 0
		for _, w := range workers {
			if k, ok := w.(interface{ notificationKind() string }); ok && k.notificationKind() != "" {
				recording++
			}
		}
		So(recording, ShouldEqual, 11)

		eventTypes := map[string]bool{}
		names := map[string]bool{}
		for _, w := range workers {
			m, ok := w.(emailWorkerMeta)
			So(ok, ShouldBeTrue)
			eventType, name := m.meta()

			Convey(name+" consumes a known event type under a non-empty name", func() {
				So(events.IsKnownEventType(events.EventType(eventType)), ShouldBeTrue)
				So(eventType, ShouldNotBeEmpty)
				So(name, ShouldNotBeEmpty)
			})

			eventTypes[eventType], names[name] = true, true
		}

		Convey("Every worker has its own event type and its own name", func() {
			So(eventTypes, ShouldHaveLength, len(workers))
			So(names, ShouldHaveLength, len(workers))
		})
	})
}
