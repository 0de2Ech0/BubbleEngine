package watch

import "log"

func Observe(attempt int, rule, phase string) {
	log.Printf("contract %s %d %s", phase, attempt, rule)
}
