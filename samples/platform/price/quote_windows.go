package price

const unit = 7

func quote(kg int) (int, error) { return kg * unit, nil }
