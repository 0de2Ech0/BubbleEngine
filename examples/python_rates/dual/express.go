package carrier

// Only the two-entry experiment includes this private implementation.
// BE generates the public Express and Rate wrappers independently.
func express(region, grams int) (int, error) {
	return quote(region, grams)
}
