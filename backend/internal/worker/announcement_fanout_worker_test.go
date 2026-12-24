package worker

import (
	"context"
	"errors"
	admindomain "learnflow_backend/internal/admin/domain"
	"learnflow_backend/internal/events"
	"learnflow_backend/internal/shared/testutil"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	. "github.com/smartystreets/goconvey/convey"
)

func TestAnnouncementFanOutWorkerParseMessage(t *testing.T) {
	Convey("Given an AnnouncementFanOutWorker", t, func() {
		Convey("When the message is invalid JSON", func() {
			w := newTestAnnouncementFanOutWorker(&testutil.MockQueryRunner{}, testutil.UnreachableRedis(), &testutil.MockAnnouncementRepo{}, defaultTestEntityConfigs())

			_, _, key, err := w.parseMessage(context.Background(), "not-json")

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "unmarshal")
			So(key, ShouldBeEmpty)
		})

		Convey("When validatePayload fails (missing AnnouncementID)", func() {
			w := newTestAnnouncementFanOutWorker(&testutil.MockQueryRunner{}, testutil.UnreachableRedis(), &testutil.MockAnnouncementRepo{}, defaultTestEntityConfigs())

			_, _, key, err := w.parseMessage(context.Background(), `{"announcement_id":""}`)

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "missing fields")
			So(key, ShouldBeEmpty)
		})

		Convey("When the idempotency check fails (redis unreachable)", func() {
			announcementRepo := &testutil.MockAnnouncementRepo{
				GetAnnouncementByIDFn: func(_ context.Context, _ string) (*admindomain.Announcement, error) {
					return &admindomain.Announcement{ID: "ann-1", Channels: []admindomain.Channel{admindomain.EmailChannel}}, nil
				},
			}
			w := newTestAnnouncementFanOutWorker(&testutil.MockQueryRunner{}, testutil.UnreachableRedis(), announcementRepo, defaultTestEntityConfigs())

			_, _, key, err := w.parseMessage(context.Background(), `{"announcement_id":"ann-1"}`)

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "idempotency check")
			So(key, ShouldBeEmpty)
		})

		Convey("When the announcement has no email channel (redis is never reached)", func() {
			announcementRepo := &testutil.MockAnnouncementRepo{
				GetAnnouncementByIDFn: func(_ context.Context, _ string) (*admindomain.Announcement, error) {
					return &admindomain.Announcement{ID: "ann-1", Channels: []admindomain.Channel{admindomain.BannerChannel}}, nil
				},
			}
			w := newTestAnnouncementFanOutWorker(&testutil.MockQueryRunner{}, testutil.UnreachableRedis(), announcementRepo, defaultTestEntityConfigs())

			payload, announcement, key, err := w.parseMessage(context.Background(), `{"announcement_id":"ann-1"}`)

			So(err, ShouldEqual, errNotEmailAnnouncement)
			So(payload, ShouldBeNil)
			So(announcement, ShouldBeNil)
			So(key, ShouldBeEmpty)
		})
	})
}

func TestAnnouncementFanOutWorkerValidatePayload(t *testing.T) {
	Convey("Given an AnnouncementFanOutWorker", t, func() {
		Convey("When AnnouncementID is empty", func() {
			w := newTestAnnouncementFanOutWorker(&testutil.MockQueryRunner{}, nil, &testutil.MockAnnouncementRepo{}, defaultTestEntityConfigs())

			_, err := w.validatePayload(context.Background(), events.AnnouncementPayload{})

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "missing fields")
		})

		Convey("When fetchAnnouncement fails", func() {
			announcementRepo := &testutil.MockAnnouncementRepo{
				GetAnnouncementByIDFn: func(_ context.Context, _ string) (*admindomain.Announcement, error) {
					return nil, testutil.ErrDBUnexpected
				},
			}
			w := newTestAnnouncementFanOutWorker(&testutil.MockQueryRunner{}, nil, announcementRepo, defaultTestEntityConfigs())

			_, err := w.validatePayload(context.Background(), events.AnnouncementPayload{AnnouncementID: "ann-1"})

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "fetchAnnouncement")
		})

		Convey("When checkEntityExists fails", func() {
			announcementRepo := &testutil.MockAnnouncementRepo{
				GetAnnouncementByIDFn: func(_ context.Context, _ string) (*admindomain.Announcement, error) {
					return &admindomain.Announcement{ID: "ann-1", EntityType: testutil.Ptr(admindomain.EntityType("bogus"))}, nil
				},
			}
			w := newTestAnnouncementFanOutWorker(&testutil.MockQueryRunner{}, nil, announcementRepo, defaultTestEntityConfigs())

			_, err := w.validatePayload(context.Background(), events.AnnouncementPayload{AnnouncementID: "ann-1"})

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "invalid announcement entity type")
		})

		Convey("When everything succeeds (platform-wide announcement)", func() {
			want := &admindomain.Announcement{ID: "ann-1"}
			announcementRepo := &testutil.MockAnnouncementRepo{
				GetAnnouncementByIDFn: func(_ context.Context, _ string) (*admindomain.Announcement, error) {
					return want, nil
				},
			}
			w := newTestAnnouncementFanOutWorker(&testutil.MockQueryRunner{}, nil, announcementRepo, defaultTestEntityConfigs())

			got, err := w.validatePayload(context.Background(), events.AnnouncementPayload{AnnouncementID: "ann-1"})

			So(err, ShouldBeNil)
			So(got, ShouldEqual, want)
		})
	})
}

func TestAnnouncementFanOutWorkerFetchAnnouncement(t *testing.T) {
	Convey("Given an AnnouncementFanOutWorker", t, func() {
		Convey("When the repository returns an error", func() {
			announcementRepo := &testutil.MockAnnouncementRepo{
				GetAnnouncementByIDFn: func(_ context.Context, _ string) (*admindomain.Announcement, error) {
					return nil, testutil.ErrDBUnexpected
				},
			}
			w := newTestAnnouncementFanOutWorker(&testutil.MockQueryRunner{}, nil, announcementRepo, defaultTestEntityConfigs())

			_, err := w.fetchAnnouncement(context.Background(), "ann-1")

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "fetchAnnouncement")
		})

		Convey("When the announcement doesn't exist ", func() {
			announcementRepo := &testutil.MockAnnouncementRepo{
				GetAnnouncementByIDFn: func(_ context.Context, _ string) (*admindomain.Announcement, error) {
					return nil, admindomain.ErrAnnouncementNotFound
				},
			}
			w := newTestAnnouncementFanOutWorker(&testutil.MockQueryRunner{}, nil, announcementRepo, defaultTestEntityConfigs())

			_, err := w.fetchAnnouncement(context.Background(), "ann-1")

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "doesn't exist")
		})

		Convey("When the announcement is found", func() {
			want := &admindomain.Announcement{ID: "ann-1"}
			announcementRepo := &testutil.MockAnnouncementRepo{
				GetAnnouncementByIDFn: func(_ context.Context, _ string) (*admindomain.Announcement, error) {
					return want, nil
				},
			}
			w := newTestAnnouncementFanOutWorker(&testutil.MockQueryRunner{}, nil, announcementRepo, defaultTestEntityConfigs())

			got, err := w.fetchAnnouncement(context.Background(), "ann-1")

			So(err, ShouldBeNil)
			So(got, ShouldEqual, want)
		})
	})
}

func TestAnnouncementFanOutWorkerCheckEntityExists(t *testing.T) {
	Convey("Given an AnnouncementFanOutWorker", t, func() {
		w := newTestAnnouncementFanOutWorker(&testutil.MockQueryRunner{}, nil, &testutil.MockAnnouncementRepo{}, defaultTestEntityConfigs())

		Convey("When EntityType is nil (platform-wide)", func() {
			err := w.checkEntityExists(context.Background(), &admindomain.Announcement{})
			So(err, ShouldBeNil)
		})

		Convey("When EntityType is unknown", func() {
			err := w.checkEntityExists(context.Background(), &admindomain.Announcement{
				EntityType: testutil.Ptr(admindomain.EntityType("bogus")), EntityID: testutil.Ptr("x"),
			})
			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "invalid announcement entity type")
		})

		Convey("When checkExists returns an error", func() {
			w.entityConfigs[admindomain.CourseEntityType] = entityConfig{
				checkExists: func(_ context.Context, _ string) (bool, error) { return false, testutil.ErrDBUnexpected },
			}
			err := w.checkEntityExists(context.Background(), &admindomain.Announcement{
				EntityType: testutil.Ptr(admindomain.CourseEntityType), EntityID: testutil.Ptr("course-1"),
			})
			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "checkEntityExists")
			So(err.Error(), ShouldNotContainSubstring, "invalid payload")
		})

		Convey("When the entity doesn't exist", func() {
			w.entityConfigs[admindomain.CourseEntityType] = entityConfig{
				checkExists: func(_ context.Context, _ string) (bool, error) { return false, nil },
			}
			err := w.checkEntityExists(context.Background(), &admindomain.Announcement{
				EntityType: testutil.Ptr(admindomain.CourseEntityType), EntityID: testutil.Ptr("course-1"),
			})
			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "doesn't exist")
		})

		Convey("When the entity exists", func() {
			err := w.checkEntityExists(context.Background(), &admindomain.Announcement{
				EntityType: testutil.Ptr(admindomain.CourseEntityType), EntityID: testutil.Ptr("course-1"),
			})
			So(err, ShouldBeNil)
		})
	})
}

func TestAnnouncementFanOutWorkerGenerateIdempotencyKey(t *testing.T) {
	runIdempotencyKeyTest(t, "AnnouncementPayload",
		events.AnnouncementPayload{AnnouncementID: "ann-1"},
		generateIdempotencyKey,
		"announcement:approved:ann-1",
	)
}

func TestAnnouncementFanOutWorkerProcessAndHandleFailureSuccess(t *testing.T) {
	Convey("Given an AnnouncementFanOutWorker", t, func() {
		Convey("When fanOut succeeds on the first attempt", func() {
			inserts := 0
			runner := &testutil.MockQueryRunner{
				ExecFn: func(_ context.Context, _ string, _ ...any) (pgconn.CommandTag, error) {
					inserts++
					return pgconn.NewCommandTag("INSERT 0 0"), nil
				},
			}
			w := newTestAnnouncementFanOutWorker(runner, testutil.UnreachableRedis(), &testutil.MockAnnouncementRepo{}, defaultTestEntityConfigs())

			// The key-finalize error against the unreachable Redis is only logged; the fan-out ran exactly once.
			w.processAndHandleFailure(context.Background(), &events.AnnouncementPayload{AnnouncementID: "ann-1"}, &admindomain.Announcement{ID: "ann-1"}, "key")

			So(inserts, ShouldEqual, 1)
		})
	})
}

func TestAnnouncementFanOutWorkerBuildRecipientQuery(t *testing.T) {
	Convey("Given an AnnouncementFanOutWorker", t, func() {
		w := newTestAnnouncementFanOutWorker(&testutil.MockQueryRunner{}, nil, &testutil.MockAnnouncementRepo{}, defaultTestEntityConfigs())

		Convey("When the announcement is platform-wide (EntityType nil)", func() {
			query, args, err := w.buildRecipientQuery(&admindomain.Announcement{})

			So(err, ShouldBeNil)
			So(query, ShouldEqual, queryPlatformRecipients)
			So(args, ShouldBeNil)
		})

		Convey("When EntityType is unknown", func() {
			_, _, err := w.buildRecipientQuery(&admindomain.Announcement{EntityType: testutil.Ptr(admindomain.EntityType("bogus"))})

			So(err, ShouldNotBeNil)
		})

		Convey("When EntityType is article (no EntityID arg)", func() {
			query, args, err := w.buildRecipientQuery(&admindomain.Announcement{
				EntityType: testutil.Ptr(admindomain.ArticleEntityType), EntityID: testutil.Ptr("article-1"),
			})

			So(err, ShouldBeNil)
			So(query, ShouldEqual, queryPlatformRecipients)
			So(args, ShouldBeNil)
		})

		Convey("When EntityType is course (takes EntityID arg)", func() {
			query, args, err := w.buildRecipientQuery(&admindomain.Announcement{
				EntityType: testutil.Ptr(admindomain.CourseEntityType), EntityID: testutil.Ptr("course-1"),
			})

			So(err, ShouldBeNil)
			So(query, ShouldEqual, queryCourseRecipients)
			So(args, ShouldResemble, []any{testutil.Ptr("course-1")})
		})
	})
}

func TestAnnouncementFanOutWorkerHandleMessageError(t *testing.T) {
	Convey("Given a fan-out worker that records its DLQ writes", t, func() {
		var execs []execCall
		runner := &testutil.MockQueryRunner{
			ExecFn: func(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
				execs = append(execs, execCall{sql: sql, args: args})
				return pgconn.CommandTag{}, nil
			},
		}
		w := newTestAnnouncementFanOutWorker(runner, nil, &testutil.MockAnnouncementRepo{}, defaultTestEntityConfigs())
		const raw = `{"announcement_id":"ann-1"}`

		Convey("A duplicate and a non-email announcement are skipped, nothing is written", func() {
			w.handleMessageError(context.Background(), raw, errAlreadyProcessed)
			w.handleMessageError(context.Background(), raw, errNotEmailAnnouncement)

			So(execs, ShouldBeEmpty)
		})

		Convey("An invalid payload goes to the DLQ as terminal, without its content", func() {
			w.handleMessageError(context.Background(), raw, invalidPayloadError{errors.New("worker.validatePayload: missing")})

			So(execs, ShouldHaveLength, 1)
			stored, ok := execs[0].args[2].(string)
			So(ok, ShouldBeTrue)
			So(stored, ShouldContainSubstring, `"invalid_payload":true`)
			So(stored, ShouldNotContainSubstring, "ann-1")
			So(execs[0].args[4], ShouldEqual, dlqMaxAttempts)
		})

		Convey("A transient failure goes to the DLQ with the payload and zero attempts, so it is retried", func() {
			w.handleMessageError(context.Background(), raw, testutil.ErrDBUnexpected)

			So(execs, ShouldHaveLength, 1)
			So(execs[0].args[2], ShouldEqual, raw)
			So(execs[0].args[4], ShouldEqual, 0)
		})

		Convey("A write still happens when the context is already cancelled", func() {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()

			w.handleMessageError(ctx, raw, testutil.ErrDBUnexpected)

			So(execs, ShouldHaveLength, 1)
		})
	})
}

func TestAnnouncementFanOutWorkerScopedWithoutEntityID(t *testing.T) {
	Convey("Given a course announcement that carries no entity id", t, func() {
		w := newTestAnnouncementFanOutWorker(&testutil.MockQueryRunner{}, nil, &testutil.MockAnnouncementRepo{}, defaultTestEntityConfigs())

		Convey("When the entity is checked, it is an invalid payload instead of a nil dereference", func() {
			err := w.checkEntityExists(context.Background(), &admindomain.Announcement{ID: "ann-1", EntityType: testutil.Ptr(admindomain.CourseEntityType)})

			So(errors.Is(err, errInvalidPayload), ShouldBeTrue)
			So(err.Error(), ShouldContainSubstring, "without an entity id")
		})
	})
}

func TestAnnouncementFanOutWorkerFanOut(t *testing.T) {
	Convey("Given an AnnouncementFanOutWorker whose database records its statements", t, func() {
		var gotQuery string
		var gotArgs []any
		var execErr error
		runner := &testutil.MockQueryRunner{ExecFn: func(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
			gotQuery, gotArgs = sql, args
			return pgconn.NewCommandTag("INSERT 0 1"), execErr
		}}
		w := newTestAnnouncementFanOutWorker(runner, nil, &testutil.MockAnnouncementRepo{}, defaultTestEntityConfigs())

		Convey("A platform-wide announcement is inserted in one statement that takes the announcement id as $1", func() {
			So(w.fanOut(context.Background(), &admindomain.Announcement{ID: "ann-1"}), ShouldBeNil)

			So(gotQuery, ShouldContainSubstring, "INSERT INTO announcement_email_deliveries")
			So(gotQuery, ShouldContainSubstring, "SELECT r.id, $1::uuid FROM (")
			So(gotQuery, ShouldContainSubstring, "ON CONFLICT (user_id, announcement_id) DO NOTHING")
			So(gotArgs, ShouldResemble, []any{"ann-1"})
		})

		Convey("A scoped announcement passes the entity id first and the announcement id second", func() {
			entityID := "course-1"
			announcement := &admindomain.Announcement{ID: "ann-1", EntityType: testutil.Ptr(admindomain.CourseEntityType), EntityID: &entityID}

			So(w.fanOut(context.Background(), announcement), ShouldBeNil)

			So(gotQuery, ShouldContainSubstring, "SELECT r.id, $2::uuid FROM (")
			So(gotArgs, ShouldResemble, []any{&entityID, "ann-1"})
		})

		Convey("When the entity type is invalid, nothing is inserted", func() {
			err := w.fanOut(context.Background(), &admindomain.Announcement{EntityType: testutil.Ptr(admindomain.EntityType("bogus"))})

			So(err, ShouldNotBeNil)
			So(err.Error(), ShouldContainSubstring, "fanOut")
			So(gotQuery, ShouldBeEmpty)
		})

		Convey("When the insert fails, the error names fanOut and keeps the cause", func() {
			execErr = testutil.ErrDBUnexpected

			err := w.fanOut(context.Background(), &admindomain.Announcement{ID: "ann-1"})

			So(err, ShouldWrap, testutil.ErrDBUnexpected)
			So(err.Error(), ShouldContainSubstring, "worker.fanOut")
		})
	})
}
