package testutil

import (
	"errors"
	"testing"

	. "github.com/smartystreets/goconvey/convey"
)

var errTooLong = errors.New("too long")

type fieldRequest struct{ Name *string }

func (r *fieldRequest) validate() error {
	if r.Name != nil && len(*r.Name) > 3 {
		return errTooLong
	}
	return nil
}

func TestFieldSpecs(t *testing.T) {
	Convey("Given a request with a field limited to 3 characters", t, func() {
		RunFieldSpecs(Field("name",
			func(r *fieldRequest, v *string) { r.Name = v },
			(*fieldRequest).validate,
			[]FieldCase[string]{
				Case[string]("nil is valid", nil, nil),
				Case("3 characters are valid", Runes(3), nil),
				Case("4 characters are rejected", Runes(4), errTooLong),
			}))
	})

	Convey("The case builders place the boundary right at the limit", t, func() {
		cases := CreateTextCases(5, errTooLong)

		So(cases, ShouldHaveLength, 4)
		So(len(*cases[2].Value), ShouldEqual, 5)
		So(cases[2].Want, ShouldBeNil)
		So(len(*cases[3].Value), ShouldEqual, 6)
		So(cases[3].Want, ShouldEqual, errTooLong)
	})

	Convey("UpdateURLCases has no empty-string case, since an update may leave a URL unset", t, func() {
		for _, c := range UpdateURLCases("a.png", errTooLong) {
			if c.Value != nil {
				So(*c.Value, ShouldNotBeEmpty)
			}
		}
	})
}

func TestRunMutations(t *testing.T) {
	Convey("Given a valid request and a validator that rejects names over 3 characters", t, func() {
		RunMutations(
			func() fieldRequest { return fieldRequest{Name: Ptr("abc")} },
			(*fieldRequest).validate,
			Unchanged[fieldRequest]("the valid request passes"),
			Mutation("a longer name is rejected", func(r *fieldRequest) { r.Name = Runes(4) }, errTooLong),
		)
	})
}
