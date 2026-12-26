// The single-version alternative stores one proof at each reservation.
// The existing verifier still checks its input key (including the
// environment), every event, and the current authority before committing.
package verify

func storedKeys(raw []byte, _ string) (string, string, bool) {
	return singleKey(raw), "", false
}

func (p *Plan) lookup(_, _ string, data []byte) []byte {
	if p.options.Force {
		return nil
	}
	return data
}

func (p *Plan) record(_, key string, stream []byte) []byte {
	return pack(key, stream)
}
