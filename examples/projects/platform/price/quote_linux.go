package price

const unit = 5

func quote(kg int) (int, error) { return kg * unit, nil }
