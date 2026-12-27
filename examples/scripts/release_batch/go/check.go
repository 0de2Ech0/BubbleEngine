package gate

import (
	"log"
	"strconv"
	"strings"

	"example.org/releases/domain"
)

// The original implementation has the same fixed minimum, 1.2.0.
func check(limit int, batch string) (int, error) {
	items, err := versions(limit, batch)
	if err != nil {
		return 0, err
	}
	log.Print("batch/1")
	for i, v := range items {
		n := strings.Split(v, ".")
		major, _ := strconv.Atoi(n[0])
		minor, _ := strconv.Atoi(n[1])
		if major < 1 || major == 1 && minor < 2 {
			return i, domain.TooOld
		}
	}
	return len(items), nil
}
