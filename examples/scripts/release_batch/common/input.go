package gate

import (
	"errors"
	"regexp"
	"strings"
)

// Restrict the wire format to the subset shared by all four parsers.
const number = `(0|[1-9][0-9]{0,2})`

var stable = regexp.MustCompile("^" + number + "\\." + number + "\\." + number + "$")

func versions(limit int, batch string) ([]string, error) {
	if limit < 1 || limit > 64 || len(batch) > 1024 {
		return nil, errors.New("invalid batch")
	}
	if batch == "" {
		return nil, nil
	}
	parts := strings.Split(batch, ",")
	if len(parts) > 64 {
		return nil, errors.New("too many releases")
	}
	for _, v := range parts {
		if !stable.MatchString(v) {
			return nil, errors.New("invalid release")
		}
	}
	return parts[:min(limit, len(parts))], nil
}
