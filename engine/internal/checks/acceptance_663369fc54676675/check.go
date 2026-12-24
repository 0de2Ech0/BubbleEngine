package acceptance

import "errors"

func Verify(id int, facts map[string]int, want int) (bool, error) {
	got, ok := facts["accepted"]
	if !ok || (want != 0 && want != 1) {
		return false, errors.New("missing decision or invalid expectation")
	}
	return got == want, nil
}
