package forge

// TreeEntry is one name in a tree of git, with git's own words for its type and
// its mode.
type TreeEntry struct {
	Path string `json:"path"`
	Type string `json:"type"`
	Mode string `json:"mode"`
	ID   string `json:"sha"`
	Size int64  `json:"size"`
}
