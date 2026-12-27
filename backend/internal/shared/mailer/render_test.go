package mailer

import (
	"context"
	"net"
	"testing"
	"time"

	. "github.com/smartystreets/goconvey/convey"
)

func TestRenderEmail(t *testing.T) {
	Convey("renderEmail", t, func() {
		Convey("valid template and data renders subject, plain and html bodies", func() {
			data := map[string]any{
				"name":            "Alice",
				"verificationUrl": "https://learnflow.dev/verify?token=abc",
				"expirationTime":  "24 hours",
			}
			subject, plainBody, htmlBody, err := renderEmail("email_verification.html", data)

			So(err, ShouldBeNil)
			So(subject, ShouldContainSubstring, "Verify your email")
			So(plainBody, ShouldContainSubstring, "Alice")
			So(htmlBody, ShouldContainSubstring, "Alice")
		})

		Convey("missing template file returns a parse error", func() {
			_, _, _, err := renderEmail("does_not_exist.html", nil)

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "renderEmail: parse text template")
		})

		Convey("data incompatible with template fields returns an execute error", func() {
			data := struct{ Name string }{Name: "Alice"}
			_, _, _, err := renderEmail("email_verification.html", data)

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "renderEmail execute")
		})
	})
}

func TestMailerSendDialFailure(t *testing.T) {
	Convey("Mailer.Send", t, func() {
		var lc net.ListenConfig
		lis, lisErr := lc.Listen(context.Background(), "tcp", "127.0.0.1:0")
		So(lisErr, ShouldBeNil)
		tcpAddr, ok := lis.Addr().(*net.TCPAddr)
		So(ok, ShouldBeTrue)
		port := tcpAddr.Port
		So(lis.Close(), ShouldBeNil)

		m := New(port, "127.0.0.1", "user", "pass", "noreply@example.com")
		m.dialer.Timeout = 2 * time.Second

		Convey("SMTP dial failure is wrapped", func() {
			err := m.Send("email_verification.html", map[string]any{
				"name":            "Alice",
				"verificationUrl": "https://learnflow.dev/verify?token=abc",
				"expirationTime":  "24 hours",
			}, CCUser{Mail: "user@example.com", Username: "Alice"}, nil)

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "mailer.Send")
		})

		Convey("template render failure is returned before dialing", func() {
			err := m.Send("does_not_exist.html", nil, CCUser{Mail: "user@example.com", Username: "Alice"}, nil)

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "renderEmail: parse text template")
		})
	})
}

func TestRenderEmailUserStatusTemplates(t *testing.T) {
	Convey("user status email templates", t, func() {
		cases := map[string]string{
			"email_user_block.html":   "blocked",
			"email_user_unblock.html": "unblocked",
			"email_user_delete.html":  "deleted",
			"email_user_restore.html": "restored",
		}
		for tmpl, word := range cases {
			Convey(tmpl+" renders subject, plain and html bodies", func() {
				subject, plainBody, htmlBody, err := renderEmail(tmpl, map[string]string{"name": "Alice"})

				So(err, ShouldBeNil)
				So(subject, ShouldContainSubstring, word)
				So(plainBody, ShouldContainSubstring, "Alice")
				So(htmlBody, ShouldContainSubstring, "Alice")
			})
		}
	})
}

func TestRenderEmailGrantAccessTemplate(t *testing.T) {
	Convey("email_grant_access.html", t, func() {
		subject, plainBody, htmlBody, err := renderEmail("email_grant_access.html", map[string]string{
			"name":      "Alice",
			"item_name": "Go Basics",
			"item_type": "course",
		})

		So(err, ShouldBeNil)
		So(subject, ShouldContainSubstring, "access")
		So(plainBody, ShouldContainSubstring, "Alice")
		So(plainBody, ShouldContainSubstring, "Go Basics")
		So(htmlBody, ShouldContainSubstring, "course")
		So(htmlBody, ShouldContainSubstring, "Go Basics")
	})
}

func TestRenderEmailBookingRescheduledTemplates(t *testing.T) {
	Convey("booking rescheduled email templates", t, func() {
		data := map[string]any{
			"name":            "Alice",
			"client_name":     "Bob",
			"old_start":       "2031-05-01 09:00 (Europe/Warsaw)",
			"new_start":       "2031-05-03 12:00 (Europe/Warsaw)",
			"duration":        "02:00",
			"consultant_name": "Carol",
		}

		Convey("every template shows the duration as hours:minutes, without a unit suffix", func() {
			for _, file := range []string{"email_booking_rescheduled_user.html", "email_booking_rescheduled_admin.html", "email_booking_consultant_changed.html"} {
				_, plainBody, htmlBody, err := renderEmail(file, data)

				So(err, ShouldBeNil)
				So(plainBody, ShouldContainSubstring, "Duration: 02:00\n")
				So(htmlBody, ShouldContainSubstring, ">02:00</td>")
			}
		})

		Convey("the user email lists both times and the consultant", func() {
			subject, plainBody, htmlBody, err := renderEmail("email_booking_rescheduled_user.html", data)

			So(err, ShouldBeNil)
			So(subject, ShouldContainSubstring, "rescheduled")
			for _, body := range []string{plainBody, htmlBody} {
				So(body, ShouldContainSubstring, "Alice")
				So(body, ShouldContainSubstring, "2031-05-01 09:00")
				So(body, ShouldContainSubstring, "2031-05-03 12:00")
				So(body, ShouldContainSubstring, "Carol")
				So(body, ShouldNotContainSubstring, "previously")
				So(body, ShouldContainSubstring, "confirmed again")
			}
		})

		Convey("the consultant email names the client and asks for confirmation", func() {
			_, plainBody, htmlBody, err := renderEmail("email_booking_rescheduled_admin.html", data)

			So(err, ShouldBeNil)
			So(plainBody, ShouldContainSubstring, "Bob")
			So(htmlBody, ShouldContainSubstring, "2031-05-03 12:00")
			So(plainBody, ShouldContainSubstring, "waiting for your confirmation")
			So(htmlBody, ShouldContainSubstring, "waiting for your confirmation")
		})

		Convey("the previous consultant is told the slot is free again", func() {
			subject, plainBody, htmlBody, err := renderEmail("email_booking_consultant_changed.html", data)

			So(err, ShouldBeNil)
			So(subject, ShouldContainSubstring, "another consultant")
			So(plainBody, ShouldContainSubstring, "Bob")
			So(plainBody, ShouldContainSubstring, "2031-05-01 09:00")
			So(htmlBody, ShouldContainSubstring, "available again")
		})

		Convey("user-supplied names are HTML-escaped", func() {
			data["client_name"] = "<script>alert(1)</script>"

			_, _, htmlBody, err := renderEmail("email_booking_rescheduled_admin.html", data)

			So(err, ShouldBeNil)
			So(htmlBody, ShouldNotContainSubstring, "<script>")
		})

		Convey("the plain-text body keeps names as typed, only the html body escapes them", func() {
			data["client_name"] = "O'Neil & Co"

			_, plainBody, htmlBody, err := renderEmail("email_booking_rescheduled_admin.html", data)

			So(err, ShouldBeNil)
			So(plainBody, ShouldContainSubstring, "O'Neil & Co")
			So(htmlBody, ShouldContainSubstring, "O&#39;Neil &amp; Co")
		})
	})
}

func TestRenderEmailBookingCreatedTemplate(t *testing.T) {
	Convey("booking created email to the consultant", t, func() {
		data := map[string]any{
			"name":        "Anna",
			"client_name": "Bob Kowalski",
			"start":       "2031-05-01 09:00 (Europe/Warsaw)",
			"duration":    "01:00",
			"goal_type":   "Recover after a breakup",
			"goal":        "Line one\nLine two",
		}

		Convey("it names the client, the time, the topic and the goal, and asks for confirmation", func() {
			subject, plainBody, htmlBody, err := renderEmail("email_booking_created_admin.html", data)

			So(err, ShouldBeNil)
			So(subject, ShouldContainSubstring, "New consultation booked")
			for _, body := range []string{plainBody, htmlBody} {
				So(body, ShouldContainSubstring, "Anna")
				So(body, ShouldContainSubstring, "Bob Kowalski")
				So(body, ShouldContainSubstring, "2031-05-01 09:00 (Europe/Warsaw)")
				So(body, ShouldContainSubstring, "01:00")
				So(body, ShouldContainSubstring, "Recover after a breakup")
				So(body, ShouldContainSubstring, "Line one")
				So(body, ShouldContainSubstring, "waiting for your confirmation")
			}
		})

		Convey("the client's goal text is escaped in the html body", func() {
			data["goal"] = "<img src=x onerror=alert(1)>"

			_, plainBody, htmlBody, err := renderEmail("email_booking_created_admin.html", data)

			So(err, ShouldBeNil)
			So(htmlBody, ShouldNotContainSubstring, "<img")
			So(plainBody, ShouldContainSubstring, "<img src=x onerror=alert(1)>")
		})
	})
}

func TestRenderEmailBookingReminderTemplates(t *testing.T) {
	Convey("booking reminder email templates", t, func() {
		data := map[string]any{
			"name":            "Bob",
			"client_name":     "Bob Kowalski",
			"consultant_name": "Anna Nowak",
			"start":           "2031-05-01 09:00 (Europe/Warsaw)",
			"duration":        "01:00",
			"hours":           "24",
		}
		cases := []struct {
			file, subject, other string
		}{
			{"email_booking_reminder_user.html", "Reminder: your consultation starts in less than 24 hours", "Anna Nowak"},
			{"email_booking_reminder_admin.html", "Reminder: consultation with Bob Kowalski in less than 24 hours", "Bob Kowalski"},
		}

		for _, c := range cases {
			Convey(c.file+" renders the subject, the hours, the time, the duration and the other party", func() {
				subject, plainBody, htmlBody, err := renderEmail(c.file, data)

				So(err, ShouldBeNil)
				So(subject, ShouldContainSubstring, c.subject)
				for _, body := range []string{plainBody, htmlBody} {
					So(body, ShouldContainSubstring, "starts in less than 24 hours")
					So(body, ShouldContainSubstring, "2031-05-01 09:00 (Europe/Warsaw)")
					So(body, ShouldContainSubstring, "01:00")
					So(body, ShouldContainSubstring, c.other)
					So(body, ShouldNotContainSubstring, "booked")
				}
			})
		}
	})
}

func TestRenderEmailFailedJobTemplates(t *testing.T) {
	Convey("failed-job digest and critical alert email templates", t, func() {
		Convey("The digest shows the total, the per type lines and points to the attachment", func() {
			data := map[string]any{"name": "Anna", "total": "7", "summary": "booking.user.created: 5\nuser.blocked: 2"}

			subject, plainBody, htmlBody, err := renderEmail("email_failed_job_digest.html", data)

			So(err, ShouldBeNil)
			So(subject, ShouldContainSubstring, "7 failed jobs")
			for _, body := range []string{plainBody, htmlBody} {
				So(body, ShouldContainSubstring, "Anna")
				So(body, ShouldContainSubstring, "booking.user.created: 5")
				So(body, ShouldContainSubstring, "user.blocked: 2")
				So(body, ShouldContainSubstring, "attached CSV")
			}
		})

		Convey("The critical alert shows what happened and when", func() {
			data := map[string]any{"name": "Anna", "reason": "a worker panicked", "detail": "worker w panicked and was restarted", "occurred_at": "2031-05-01T10:30:00Z"}

			subject, plainBody, htmlBody, err := renderEmail("email_failed_job_critical.html", data)

			So(err, ShouldBeNil)
			So(subject, ShouldContainSubstring, "critical alert")
			So(subject, ShouldContainSubstring, "a worker panicked")
			for _, body := range []string{plainBody, htmlBody} {
				So(body, ShouldContainSubstring, "worker w panicked and was restarted")
				So(body, ShouldContainSubstring, "2031-05-01T10:30:00Z")
			}
		})
	})
}

func TestRenderEmailBookingCreatedUserAndCancelledTemplates(t *testing.T) {
	Convey("booking created (client) and cancelled email templates", t, func() {
		data := map[string]any{
			"name":            "Bob",
			"client_name":     "Bob Kowalski",
			"consultant_name": "Anna Nowak",
			"start":           "2031-05-01 09:00 (Europe/Warsaw)",
			"duration":        "01:00",
			"goal_type":       "Recover after a breakup",
		}
		cases := []struct {
			file, subject string
			mentions      []string
		}{
			{"email_booking_created_user.html", "Your consultation is booked", []string{"Anna Nowak", "Recover after a breakup", "48 hours"}},
			{"email_booking_cancelled_admin.html", "A consultation was cancelled", []string{"Bob Kowalski", "available for booking again"}},
			{"email_booking_cancelled_user.html", "Your consultation was cancelled", []string{"Anna Nowak", "book another time"}},
		}

		for _, c := range cases {
			Convey(c.file+" renders the subject, the time, the duration and its own details", func() {
				subject, plainBody, htmlBody, err := renderEmail(c.file, data)

				So(err, ShouldBeNil)
				So(subject, ShouldContainSubstring, c.subject)
				for _, body := range []string{plainBody, htmlBody} {
					So(body, ShouldContainSubstring, "Bob")
					So(body, ShouldContainSubstring, "2031-05-01 09:00 (Europe/Warsaw)")
					So(body, ShouldContainSubstring, "01:00")
					for _, m := range c.mentions {
						So(body, ShouldContainSubstring, m)
					}
				}
			})
		}
	})
}

func TestRenderEmailSupportUnreadTemplates(t *testing.T) {
	Convey("Given the unread support templates", t, func() {
		data := map[string]string{"name": "Anna", "count": "3", "chatUrl": "https://learnflow.test/support/chats/c"}
		for name, subject := range map[string]string{
			"email_support_message_unread.html": "A support message is waiting for an answer",
			"email_support_reply_unread.html":   "You have an unread reply from support",
		} {
			got, plain, html, err := renderEmail(name, data)

			So(err, ShouldBeNil)
			So(got, ShouldStartWith, subject)
			So(plain, ShouldContainSubstring, "Unread messages: 3")
			So(html, ShouldContainSubstring, "Anna")
			So(plain, ShouldContainSubstring, data["chatUrl"])
			So(html, ShouldContainSubstring, `href="`+data["chatUrl"]+`"`)
		}
	})
}
