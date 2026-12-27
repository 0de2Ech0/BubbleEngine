// Package domain holds the consumer's only recoverable outcome.
package domain

type Failure int

const TooOld Failure = 1

func (Failure) Error() string { return "release below minimum" }
