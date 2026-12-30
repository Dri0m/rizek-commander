package fsbrowser

import (
	"path/filepath"
	"strings"
)

func filesystemPathSegments(value string) []PathSegment {
	clean := filepath.Clean(TrimPathStart(value))
	if clean == "" || clean == "." {
		return nil
	}
	segments := []PathSegment{{Label: string(filepath.Separator), Target: string(filepath.Separator), Root: true}}
	if clean == string(filepath.Separator) {
		return segments
	}
	current := string(filepath.Separator)
	for _, part := range strings.Split(strings.Trim(clean, string(filepath.Separator)), string(filepath.Separator)) {
		if part == "" {
			continue
		}
		current = filepath.Join(current, part)
		segments = append(segments, PathSegment{Label: part, Target: current})
	}
	return segments
}
