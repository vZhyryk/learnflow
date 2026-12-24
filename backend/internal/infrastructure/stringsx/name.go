package stringsx

import "strings"

// FullName joins a first and a last name with one space, dropping either part when it is blank.
func FullName(first, last string) string {
	return strings.TrimSpace(strings.TrimSpace(first) + " " + strings.TrimSpace(last))
}
