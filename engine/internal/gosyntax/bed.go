package gosyntax

import "strings"

// BED recognizes a reserved standalone Go line-comment directive. Recognition
// only runs on parsed comments, never on raw literals or embedded resources.
func BED(comment string) (string, bool) {
	text, ok := strings.CutPrefix(comment, "//")
	if !ok {
		return "", false
	}
	return strings.CutPrefix(strings.TrimLeft(text, " \t"), "bed:")
}
