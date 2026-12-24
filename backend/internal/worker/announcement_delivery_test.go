package worker

import (
	"encoding/json"
	"errors"
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/shared/testutil"
	"testing"
	"time"

	. "github.com/smartystreets/goconvey/convey"
)

func fakeAnnouncementDeliverScan(entry AnnouncementDeliver) func(dest ...any) error {
	return func(dest ...any) error {
		*testutil.CastStr(dest[0], 0) = entry.ID
		*testutil.CastStr(dest[1], 1) = entry.UserID
		*testutil.CastStr(dest[2], 2) = entry.AnnouncementID
		*testutil.CastStr(dest[3], 3) = entry.FirstName
		*testutil.CastStr(dest[4], 4) = entry.Title
		*testutil.CastStr(dest[5], 5) = entry.Body
		*testutil.CastStr(dest[6], 6) = entry.Email
		return nil
	}
}

func TestScanAnnouncementDeliveryPoller(t *testing.T) {
	Convey("scanAnnouncementDeliveryPoller", t, func() {
		Convey("When the row fails to scan", func() {
			_, err := scanAnnouncementDeliveryPoller(&testutil.MockRow{
				ScanFn: func(_ ...any) error { return testutil.ErrDBUnexpected },
			})

			So(err, ShouldNotBeNil)
		})

		Convey("When the row scans successfully", func() {
			entry := AnnouncementDeliver{
				ID: "delivery-1", UserID: "user-1", AnnouncementID: "ann-1",
				FirstName: "John", Title: "Big news", Body: "Something happened", Email: "user@example.com",
			}

			pollerEntry, err := scanAnnouncementDeliveryPoller(&testutil.MockRow{ScanFn: fakeAnnouncementDeliverScan(entry)})

			So(err, ShouldBeNil)
			So(pollerEntry.ID, ShouldEqual, "delivery-1")
			So(pollerEntry.EventType, ShouldEqual, events.EventAnnouncementDeliver)

			var gotPayload AnnouncementDeliver
			So(json.Unmarshal([]byte(pollerEntry.PayloadJSON), &gotPayload), ShouldBeNil)
			So(gotPayload, ShouldResemble, entry)
		})
	})
}

func TestNewAnnouncementDeliveryPoller(t *testing.T) {
	Convey("Given a NewAnnouncementDeliveryPoller", t, func() {
		Convey("When wiring the poller's SQLList", func() {
			p := NewAnnouncementDeliveryPoller(&testutil.MockQueryRunner{}, nil, testutil.NewTestLogger(), testutil.NoopTransactor{})

			So(p.sqlList.selectSQL, ShouldEqual, querySelectAnnouncements)
			So(p.sqlList.markSuccessSQL, ShouldEqual, queryMarkAnnouncementSent)
			So(p.sqlList.markFailedSQL, ShouldEqual, queryMarkAnnouncementFailed)
			So(p.pollInterval, ShouldEqual, 5*time.Second)
		})
	})
}

var errSendFailed = errors.New("send failed")

func validAnnouncementDeliver() AnnouncementDeliver {
	return AnnouncementDeliver{
		ID: "delivery-1", UserID: "user-1", AnnouncementID: "ann-1",
		FirstName: "John", Title: "Big news", Body: "Something happened", Email: "user@example.com",
	}
}

func TestAnnouncementDeliveryWorker(t *testing.T) {
	runEmailWorkerCase(t, "announcement_delivery", emailWorkerCase[AnnouncementDeliver]{
		worker:      NewAnnouncementDeliveryWorker(EmailDeps{QueryRunner: nil, Redis: nil, Logger: testutil.NewTestLogger(), Mailer: nil, BaseURL: testBaseURL}),
		valid:       validAnnouncementDeliver(),
		invalid:     AnnouncementDeliver{},
		wantMissing: []string{"UserID", "Email", "AnnouncementID", "FirstName", "Title", "Body"},
		wantKey:     "processed:announcement_delivery:user-1:ann-1",
		wantData:    map[string]string{"name": "John", "title": "Big news", "body": "Something happened"},
		wantTo:      "user@example.com",
	})
}

func TestAnnouncementDeliverRequiredFields(t *testing.T) {
	Convey("AnnouncementDeliver validation", t, func() {
		cases := map[string]func(p *AnnouncementDeliver){
			"UserID":         func(p *AnnouncementDeliver) { p.UserID = "" },
			"Email":          func(p *AnnouncementDeliver) { p.Email = "" },
			"AnnouncementID": func(p *AnnouncementDeliver) { p.AnnouncementID = "" },
			"FirstName":      func(p *AnnouncementDeliver) { p.FirstName = "" },
			"Title":          func(p *AnnouncementDeliver) { p.Title = "" },
			"Body":           func(p *AnnouncementDeliver) { p.Body = "" },
		}

		for field, mutate := range cases {
			Convey("When "+field+" is missing, only that field is reported", func() {
				p := validAnnouncementDeliver()
				mutate(&p)

				err := ValidatePayload("announcement_delivery", p)

				So(err, ShouldNotBeNil)
				So(err.Error(), ShouldContainSubstring, "["+field+"]")
				assertNoOtherFieldReported(err.Error(), field, cases)
			})
		}
	})
}

func assertNoOtherFieldReported(msg, field string, cases map[string]func(p *AnnouncementDeliver)) {
	for other := range cases {
		if other != field {
			So(msg, ShouldNotContainSubstring, "["+other+"]")
		}
	}
}
