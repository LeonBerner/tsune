// Package appletools knows how the git of macOS finds the program that it starts.
package appletools

import (
	"slices"
	"strings"
)

// WithoutCache makes the tools of macOS look for a program each time, so that no file that a step can write
// decides which program runs.
func WithoutCache(environment []string) []string {
	kept := slices.DeleteFunc(slices.Clone(environment), func(entry string) bool {
		return strings.HasPrefix(entry, "xcrun_db=") || strings.HasPrefix(entry, "xcrun_nocache=")
	})
	return append(kept, "xcrun_nocache=1")
}
