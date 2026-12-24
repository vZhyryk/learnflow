// Package ptr converts between wire-level DTOs ("" = not provided) and domain
// models (*string, nil = not provided / SQL NULL).
package ptr

// StringOrNil converts an unset (empty) wire-level string to nil for a
// nullable domain field.
func StringOrNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
