package testutil

import (
	"context"
	"testing"

	"learnflow_backend/internal/events"

	. "github.com/smartystreets/goconvey/convey"
)

func emitOnce(outbox *events.OutboxWriter) error {
	return outbox.Emit(context.Background(), events.AggregationTypeUser, "11111111-1111-4111-8111-111111111111", events.EventUserRegistered, map[string]string{})
}

func TestNewFailingOutboxAfter(t *testing.T) {
	Convey("Given an outbox that lets the first two Emit calls through", t, func() {
		outbox := NewFailingOutboxAfter(2, ErrDBUnexpected)

		Convey("The first two calls succeed and the third and later ones fail with the given error", func() {
			So(emitOnce(outbox), ShouldBeNil)
			So(emitOnce(outbox), ShouldBeNil)
			So(emitOnce(outbox), ShouldWrap, ErrDBUnexpected)
			So(emitOnce(outbox), ShouldWrap, ErrDBUnexpected)
		})
	})

	Convey("Given an outbox with ok = 0", t, func() {
		Convey("The first call already fails", func() {
			So(emitOnce(NewFailingOutboxAfter(0, ErrDBUnexpected)), ShouldWrap, ErrDBUnexpected)
		})
	})
}
