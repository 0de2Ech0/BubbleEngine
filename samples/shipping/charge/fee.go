package charge

func Quote(amount int) (int, error) {
	free, err := Eligible(amount)
	if err != nil || free {
		return 0, err
	}
	return Rate(amount)
}
