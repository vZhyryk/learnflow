package activitydomain

import (
	"encoding/json"
	"errors"
	"testing"

	. "github.com/smartystreets/goconvey/convey"
)

func validEntry() *ActivityLog {
	userID := "11111111-1111-1111-1111-111111111111"

	return &ActivityLog{
		UserID:       &userID,
		EventType:    EventTypeCreate,
		ResourceType: ResourceTypeBooking,
		ResourceID:   "22222222-2222-2222-2222-222222222222",
		MetadataJSON: json.RawMessage(`{"slot":"a"}`),
	}
}

func TestEventTypeIsValid(t *testing.T) {
	Convey("EventType.IsValid", t, func() {
		Convey("Every defined event type is listed and valid", func() {
			defined := []EventType{EventTypeCreate, EventTypeCancel, EventTypeComplete, EventTypeUpdate}

			So(EventTypes(), ShouldResemble, defined)
			for _, event := range defined {
				So(event.IsValid(), ShouldBeTrue)
			}
		})

		Convey("An unknown or empty event type is invalid", func() {
			for _, event := range []EventType{"", "explode", "CREATE", "send", "no_show"} {
				So(event.IsValid(), ShouldBeFalse)
			}
		})
	})
}

func TestResourceTypeIsValid(t *testing.T) {
	Convey("ResourceType.IsValid", t, func() {
		Convey("Every defined resource type is listed and valid", func() {
			defined := []ResourceType{ResourceTypeBooking, ResourceTypePayment, ResourceTypeArticle, ResourceTypeContent, ResourceTypeCourse}

			So(ResourceTypes(), ShouldResemble, defined)
			for _, resource := range defined {
				So(resource.IsValid(), ShouldBeTrue)
			}
		})

		Convey("An unknown or empty resource type is invalid", func() {
			for _, resource := range []ResourceType{"", "spaceship", "BOOKING", "notification", "consultation"} {
				So(resource.IsValid(), ShouldBeFalse)
			}
		})
	})
}

func TestActivityLogValidate(t *testing.T) {
	Convey("ActivityLog.Validate", t, func() {
		Convey("A complete entry is valid", func() {
			So(validEntry().Validate(), ShouldBeNil)
		})

		Convey("An anonymous entry without metadata is valid", func() {
			entry := validEntry()
			entry.UserID, entry.MetadataJSON = nil, nil

			So(entry.Validate(), ShouldBeNil)
		})

		Convey("An unknown event type is rejected and named in the error", func() {
			entry := validEntry()
			entry.EventType = "explode"

			err := entry.Validate()

			So(errors.Is(err, ErrInvalidEventType), ShouldBeTrue)
			So(err.Error(), ShouldContainSubstring, "explode")
		})

		Convey("An unknown resource type is rejected and named in the error", func() {
			entry := validEntry()
			entry.ResourceType = "spaceship"

			err := entry.Validate()

			So(errors.Is(err, ErrInvalidResourceType), ShouldBeTrue)
			So(err.Error(), ShouldContainSubstring, "spaceship")
		})

		Convey("An empty resource id is rejected", func() {
			entry := validEntry()
			entry.ResourceID = ""

			So(errors.Is(entry.Validate(), ErrResourceIDRequired), ShouldBeTrue)
		})

		Convey("Metadata that is not JSON is rejected", func() {
			entry := validEntry()
			entry.MetadataJSON = json.RawMessage(`{broken`)

			So(errors.Is(entry.Validate(), ErrInvalidMetadata), ShouldBeTrue)
		})

		Convey("The event type is checked before the resource type", func() {
			entry := validEntry()
			entry.EventType, entry.ResourceType = "explode", "spaceship"

			So(errors.Is(entry.Validate(), ErrInvalidEventType), ShouldBeTrue)
		})
	})
}
