// Package domain gives the two locations one vocabulary for public failures.
package domain

type Fault int

const (
	Busy Fault = iota + 1
	Expired
	NoRoute
)

func (f Fault) Error() string {
	switch f {
	case Busy:
		return "busy"
	case Expired:
		return "expired"
	default:
		return "no route"
	}
}
