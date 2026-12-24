package verify

import (
	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/model"
)

func Targets(view emit.View, at string) ([]string, error) {
	node, err := view.Root.Find(at)
	if err != nil {
		return nil, err
	}
	target := "./..."
	if node.Dir == "." && node.Go != "" && at != "." {
		target = "."
	} else if node.Dir != "." {
		target = "./" + node.Dir
		if node.Go == "" {
			target += "/..."
		}
	}
	args := []string{target}
	if target != "./..." {
		for _, ref := range model.Keys(view.Probes) {
			args = append(args, "./"+view.Probes[ref].Dir)
		}
		for _, ref := range model.Keys(view.Checkers) {
			args = append(args, "./"+view.Checkers[ref].Dir+"/...")
		}
	}
	return args, nil
}
