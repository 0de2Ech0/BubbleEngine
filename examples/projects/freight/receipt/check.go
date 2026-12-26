package receipt

import "errors"

func Verify(input int, facts map[string]int, want int) (bool, error) {
	if input < 1 || input > 4 {
		return false, errors.New("unknown order fixture")
	}
	for _, key := range []string{"cents", "grams", "pieces", "sum", "restricted"} {
		if _, ok := facts[key]; !ok {
			return false, errors.New("missing fact " + key)
		}
	}
	return facts["cents"] == want && facts["grams"] == 350 && facts["pieces"] == 2 && facts["sum"] == 350 && (facts["restricted"] == 1) == (input == 3), nil
}
