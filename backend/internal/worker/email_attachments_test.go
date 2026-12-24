package worker

import (
	"context"
	"testing"

	"learnflow_backend/internal/infrastructure/db"
	"learnflow_backend/internal/shared/mailer"
	"learnflow_backend/internal/shared/testutil"

	. "github.com/smartystreets/goconvey/convey"
)

func TestEmailWorkerSendAttachments(t *testing.T) {
	Convey("Given an email worker that attaches files", t, func() {
		var sent []string
		var attachErr error
		cleaned := false
		w := newTestEmailWorker()
		w.mailer = &mockMailer{send: func(_ string, _ any, _ mailer.CCUser, files []string) error {
			So(cleaned, ShouldBeFalse)
			sent = files
			return nil
		}}
		w.cfg.Attachments = func(context.Context, db.QueryRunner, testPayload) ([]string, func(), error) {
			return []string{"report.csv"}, func() { cleaned = true }, attachErr
		}

		Convey("The files are sent and removed only afterwards", func() {
			So(w.send(context.Background(), testPayload{}), ShouldBeNil)

			So(sent, ShouldResemble, []string{"report.csv"})
			So(cleaned, ShouldBeTrue)
		})

		Convey("A failure to build them sends nothing", func() {
			attachErr = testutil.ErrDBUnexpected

			err := w.send(context.Background(), testPayload{})

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "attachments")
			So(sent, ShouldBeNil)
		})
	})
}
