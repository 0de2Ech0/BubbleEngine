package model

const FormatVersion = 2

// readable selects supported formats. The public entry rejects negative IDs.
func readable(version int) (bool, error) {
	return version == FormatVersion, nil
}
