package markdown_test

import (
	"testing"

	"github.com/LeonBerner/tsune/internal/platform/markdown"
)

func TestACutLeavesNoBlockOfCodeOpen(t *testing.T) {
	for name, row := range map[string]struct {
		kept, rest string
		want       string
	}{
		"in the line that opens the block":           {"a\n```go", "lang\nb\n```", "a\n…"},
		"in the marks that open the block":           {"a\n```", "`\nb\n````", "a\n…"},
		"before the backtick that makes it no block": {"a\n```b", "c ` d", "a\n…"},
		"in the marks that close the block":          {"```\nabcdef\n```", "`", "```\nabcdef…\n```"},
		"after a line in the block with a fence":     {"```\nab\n``` go\nabcdef", "g\n```", "```\nab\n``` go\nab…\n```"},
		"just after a line like the closing one":     {"```\nab\n```éééé", "\n```", "```\nab…\n```"},
		"after three backticks with a backtick":      {"``` a ` b\nabcdef", "g", "``` a ` b\nabcdef…"},
		"after a line with four spaces":              {"a\n    ```\nabcdef", "g", "a\n    ```\nabcdef…"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := markdown.Cut(row.kept+row.rest, len(row.kept), "…"); got != row.want {
				t.Errorf("Cut gives %q, want %q", got, row.want)
			}
		})
	}
}
