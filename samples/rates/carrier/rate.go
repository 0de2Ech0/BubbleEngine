// Package carrier quotes cents for a region and a weight in grams.
// Regions stand for the different outcomes of a read-only tariff service.
package carrier

import (
	"context"
	"errors"
	"io/fs"
	"os"

	"example.org/rates/domain"
)

func rate(region, grams int) (int, error) {
	switch region {
	case 0:
		return 20 + grams/100, nil
	case 2:
		data, err := os.ReadFile("ready.txt")
		if err == nil && string(data) == "ready" {
			return 22, nil
		}
		if err != nil && !os.IsNotExist(err) {
			return 7, err
		}
	case 6:
		return 7, domain.NoRoute
	case 7:
		return 7, context.Canceled
	case 8:
		return 7, context.DeadlineExceeded
	case 9:
		return 7, fs.ErrPermission
	case 10:
		return -5, nil
	case 11:
		return 7, errors.Join(domain.Busy, context.Canceled)
	}
	return 7, domain.Busy
}
