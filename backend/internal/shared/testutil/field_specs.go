package testutil

import (
	"errors"
	"strings"

	//nolint:staticcheck // project convention — dot-import Convey, same as every *_test.go file
	. "github.com/smartystreets/goconvey/convey"
)

// FieldCase is one value for a request field and the error its validator must return (nil: the value is valid).
type FieldCase[V any] struct {
	Name  string
	Value *V
	Want  error
}

// Case builds a FieldCase.
func Case[V any](name string, value *V, want error) FieldCase[V] {
	return FieldCase[V]{Name: name, Value: value, Want: want}
}

// FieldSpec ties one request field of type R to its validator and the cases it must handle.
type FieldSpec[R, V any] struct {
	name     string
	set      func(*R, *V)
	validate func(*R) error
	cases    []FieldCase[V]
}

// Field builds a FieldSpec: set stores a case value into a zero request, validate is the field's validator.
func Field[R, V any](name string, set func(*R, *V), validate func(*R) error, cases []FieldCase[V]) FieldSpec[R, V] {
	return FieldSpec[R, V]{name: name, set: set, validate: validate, cases: cases}
}

// RunFieldSpecs registers one Convey per spec and case; call it inside a Convey block.
func RunFieldSpecs[R, V any](specs ...FieldSpec[R, V]) {
	for _, spec := range specs {
		for _, tc := range spec.cases {
			Convey(spec.name+": "+tc.Name, func() {
				var req R
				spec.set(&req, tc.Value)

				ExpectErr(spec.validate(&req), tc.Want)
			})
		}
	}
}

// ExpectErr asserts that err is nil when want is nil, and matches want via errors.Is otherwise.
func ExpectErr(err, want error) {
	if want == nil {
		So(err, ShouldBeNil)
		return
	}
	So(errors.Is(err, want), ShouldBeTrue)
}

// Runes returns a pointer to a string of n characters.
func Runes(n int) *string { return Ptr(strings.Repeat("A", n)) }

// CreateTextCases covers an optional create field limited to limit characters.
func CreateTextCases(limit int, err error) []FieldCase[string] {
	return []FieldCase[string]{
		Case[string]("nil is valid", nil, nil),
		Case("empty is invalid", Ptr(""), err),
		Case("limit is valid (boundary)", Runes(limit), nil),
		Case("limit+1 is invalid (boundary)", Runes(limit+1), err),
	}
}

// UpdateTextCases covers an optional update field limited to limit characters.
func UpdateTextCases(limit int, err error) []FieldCase[string] {
	return []FieldCase[string]{
		Case[string]("nil is valid", nil, nil),
		Case("empty is invalid", Ptr(""), err),
		Case("non-empty is valid", Ptr("not empty"), nil),
		Case("limit is valid (boundary)", Runes(limit), nil),
		Case("limit+1 is invalid (boundary)", Runes(limit+1), err),
	}
}

// CreateURLCases covers an optional create URL that must be https.
func CreateURLCases(path string, err error) []FieldCase[string] {
	return []FieldCase[string]{
		Case[string]("nil is valid", nil, nil),
		Case("empty is invalid", Ptr(""), err),
		Case("non-https is invalid", Ptr("http://example.com/"+path), err),
		Case("valid https URL", Ptr("https://example.com/"+path), nil),
	}
}

// UpdateURLCases covers an optional update URL that must be https.
func UpdateURLCases(path string, err error) []FieldCase[string] {
	return []FieldCase[string]{
		Case[string]("nil is valid", nil, nil),
		Case("non-https is invalid", Ptr("http://example.com/"+path), err),
		Case("valid https URL", Ptr("https://example.com/"+path), nil),
	}
}

// CreateCountCases covers an optional positive create counter.
func CreateCountCases(valid int, err error) []FieldCase[int] {
	return []FieldCase[int]{
		Case[int]("nil is valid", nil, nil),
		Case("positive value is valid", Ptr(valid), nil),
		Case("zero is invalid", Ptr(0), err),
		Case("negative value is invalid", Ptr(-1), err),
	}
}

// UpdateCountCases covers an optional positive update counter.
func UpdateCountCases(valid int, err error) []FieldCase[int] {
	return []FieldCase[int]{
		Case[int]("nil is valid", nil, nil),
		Case("zero is invalid", Ptr(0), err),
		Case("positive value is valid", Ptr(valid), nil),
	}
}

// ReadyCases covers a field that must be present and non-empty before publishing.
func ReadyCases(valid string, err error) []FieldCase[string] {
	return []FieldCase[string]{
		Case[string]("nil is invalid", nil, err),
		Case("empty is invalid", Ptr(""), err),
		Case("non-empty is valid", Ptr(valid), nil),
	}
}

// MutationCase is one change applied to a valid request and the error the request's Validate must then return.
type MutationCase[R any] struct {
	name   string
	mutate func(*R)
	want   error
}

// Mutation builds a MutationCase that applies mutate to a valid request and expects want (nil: still valid).
func Mutation[R any](name string, mutate func(*R), want error) MutationCase[R] {
	return MutationCase[R]{name: name, mutate: mutate, want: want}
}

// Unchanged builds a MutationCase that leaves the valid request as it is and expects no error.
func Unchanged[R any](name string) MutationCase[R] {
	return MutationCase[R]{name: name, mutate: func(*R) {}}
}

// RunMutations registers one Convey per case: build a valid request, mutate it, check the error of validate.
// Call it inside a Convey block.
func RunMutations[R any](valid func() R, validate func(*R) error, cases ...MutationCase[R]) {
	for _, tc := range cases {
		Convey(tc.name, func() {
			req := valid()
			tc.mutate(&req)

			ExpectErr(validate(&req), tc.want)
		})
	}
}
