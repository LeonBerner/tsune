package tsunev1

import "embed"

// Source holds the .proto files of this package, because a descriptor in Go has no comments.
//
//go:embed *.proto
var Source embed.FS
