package model

import (
	"fmt"
	"io/fs"
	"path"
	"strings"
)

// SafeName uses a portable namespace even when materializing on Linux.
func SafeName(name string) bool {
	if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "\\:*?\"<>|") {
		return false
	}
	for _, r := range name {
		if r < 32 {
			return false
		}
	}
	for _, part := range strings.Split(name, "/") {
		lower := strings.ToLower(part)
		if strings.HasSuffix(lower, ".") || strings.HasSuffix(lower, " ") {
			return false
		}
		switch lower {
		case ".git", ".be", ".bubble":
			return false
		}
		stem, _, _ := strings.Cut(lower, ".")
		stem = strings.TrimRight(stem, " ")
		switch stem {
		case "con", "nul", "aux", "prn", "conin$", "conout$":
			return false
		}
		if strings.HasPrefix(stem, "com") || strings.HasPrefix(stem, "lpt") {
			tail := stem[3:]
			if len([]rune(tail)) == 1 && strings.Contains("0123456789¹²³", tail) {
				return false
			}
		}
	}
	return true
}

// CheckPaths checks files and all their parents in one portable namespace.
// Pass the union of old and new names when planning a checkout. This avoids
// order-dependent renames or file-to-directory transitions during recovery.
func CheckPaths(files []string) error {
	type entry struct {
		name string
		dir  bool
	}
	seen := make(map[string]entry, len(files))
	for _, file := range files {
		if !SafeName(file) {
			return fmt.Errorf("unsafe path %q", file)
		}
		for name := file; name != "."; name = path.Dir(name) {
			key := strings.ToUpper(strings.ToLower(name))
			item := entry{name, name != file}
			if prior, ok := seen[key]; ok {
				if prior.dir != item.dir {
					return fmt.Errorf("%q conflicts with file or directory %q", file, prior.name)
				}
				if prior.name != name {
					return fmt.Errorf("ambiguous paths %q and %q", prior.name, name)
				}
				break
			}
			seen[key] = item
		}
	}
	return nil
}
