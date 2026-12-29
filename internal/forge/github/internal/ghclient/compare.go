package ghclient

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"

	"github.com/LeonBerner/tsune/internal/forge"
)

// maxComparedFiles is where GitHub ends the list of files of a comparison, with no word about the rest.
const maxComparedFiles = 300

// GitHub refuses the diff of a pull request over these limits. It has no such limits for the diff of a
// comparison, so Tsune keeps them, and a person merges a larger change.
const (
	maxDiffLines = 20000
	maxDiffFiles = 300
)

type comparison struct {
	AheadBy  *int `json:"ahead_by"`
	BehindBy *int `json:"behind_by"`
	Commits  []struct {
		Parents []struct{} `json:"parents"`
	} `json:"commits"`
	Files []struct {
		Status string `json:"status"`
	} `json:"files"`
}

func (c comparison) merges() bool {
	for _, commit := range c.Commits {
		if len(commit.Parents) > 1 {
			return true
		}
	}
	return false
}

// removed is also true for a status that Tsune does not know.
func (c comparison) removed() bool {
	for _, file := range c.Files {
		if !slices.Contains([]string{"added", "modified", "changed", "copied", "unchanged"}, file.Status) {
			return true
		}
	}
	return false
}

func (c comparison) hasAllFiles() bool { return c.Files != nil && len(c.Files) < maxComparedFiles }

func (c *Client) compare(ctx context.Context, repository, base, head, query string) (comparison, error) {
	const operation = "compare commits"
	var found comparison
	err := c.REST(ctx, repository, operation, http.MethodGet, comparePath(repository, base, head)+query, nil, &found)
	if err == nil && (found.AheadBy == nil || found.BehindBy == nil) {
		err = &Error{Kind: ErrorMalformed, Operation: operation, Detail: "no ahead_by or behind_by in GitHub's answer"}
	}
	return found, err
}

func comparePath(repository, base, head string) string {
	return fmt.Sprintf("repos/%s/compare/%s...%s", repository, url.PathEscape(base), url.PathEscape(head))
}

func (c *Client) Compare(ctx context.Context, repository string, number int, head string) (forge.Comparison, error) {
	branch, err := c.baseBranch(ctx, repository, number)
	if err != nil {
		return forge.Comparison{}, err
	}
	base, err := c.branchCommit(ctx, repository, branch)
	if err != nil {
		return forge.Comparison{}, err
	}
	ofHead, err := c.compare(ctx, repository, base, head, "")
	if err != nil {
		return forge.Comparison{}, err
	}
	method, err := c.mergeMethod(ctx, repository)
	if err != nil {
		return forge.Comparison{}, err
	}
	found := forge.Comparison{
		Base: base, Ahead: *ofHead.AheadBy, Behind: *ofHead.BehindBy,
		Merges: ofHead.merges(), Removed: ofHead.removed(),
		Incomplete: len(ofHead.Commits) != *ofHead.AheadBy || !ofHead.hasAllFiles(),
		RebaseOnly: method == rebaseMethod,
	}
	if found.Behind == 0 {
		return found, nil
	}
	// The first page has each file that GitHub lists, whatever the number of commits on it.
	ofBase, err := c.compare(ctx, repository, head, base, "?per_page=1")
	if err != nil {
		return forge.Comparison{}, err
	}
	found.Removed = found.Removed || ofBase.removed()
	found.Incomplete = found.Incomplete || !ofBase.hasAllFiles()
	return found, nil
}

// branchCommit names the branch in full, because a tag can have the same short name.
func (c *Client) branchCommit(ctx context.Context, repository, branch string) (string, error) {
	const operation = "read base branch"
	var found struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	err := c.REST(ctx, repository, operation, http.MethodGet, fmt.Sprintf("repos/%s/git/ref/heads/%s", repository, escapeBranch(branch)), nil, &found)
	if err == nil && found.Object.SHA == "" {
		err = &Error{Kind: ErrorMalformed, Operation: operation, Detail: "no commit in GitHub's answer"}
	}
	return found.Object.SHA, err
}

// Diff never truncates a diff. One over maxDiffLines, maxDiffFiles or maxOutputBytes is an ErrorTooLarge.
func (c *Client) Diff(ctx context.Context, repository, base, head string) (string, error) {
	if err := validRepository(repository); err != nil {
		return "", err
	}
	const operation = "read diff"
	output, err := c.run(ctx, repository, operation, nil, "api", "--method", http.MethodGet, "-H", "Accept: application/vnd.github.diff", comparePath(repository, base, head))
	if err != nil {
		return string(output), err
	}
	// A line of a file has a mark in front of it, so only the header of a file starts with these words.
	files := bytes.Count(append([]byte("\n"), output...), []byte("\ndiff --git "))
	for _, limit := range []struct {
		name       string
		found, max int
	}{{"lines", bytes.Count(output, []byte("\n")), maxDiffLines}, {"files", files, maxDiffFiles}} {
		if limit.found > limit.max {
			return "", &Error{Kind: ErrorTooLarge, Operation: operation, Detail: fmt.Sprintf("the diff exceeded the maximum number of %s (%d)", limit.name, limit.max)}
		}
	}
	return string(output), nil
}
