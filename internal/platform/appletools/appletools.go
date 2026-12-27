// Package appletools knows how the git of macOS finds the program that it starts.
package appletools

import "slices"

// WithoutCache makes the tools of macOS look for a program each time, so that no file that a step can write
// decides which program runs. The name of the cache stays, because the tools can still write there, and an error
// about it would go into the output of git.
func WithoutCache(environment []string) []string {
	return append(slices.Clone(environment), "xcrun_nocache=1")
}
