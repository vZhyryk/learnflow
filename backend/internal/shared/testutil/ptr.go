package testutil

// Ptr returns a pointer to a copy of v, for optional fields in test fixtures.
func Ptr[T any](v T) *T { return &v }
