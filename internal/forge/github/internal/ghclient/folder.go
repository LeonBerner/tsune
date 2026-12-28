package ghclient

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/LeonBerner/tsune/internal/forge"
)

// Tree lists everything below a tree. GitHub truncates a list that is too long
// for it.
func (c *Client) Tree(ctx context.Context, repository, id string) (entries []forge.TreeEntry, truncated bool, err error) {
	const operation = "list a folder"
	var found struct {
		SHA       string            `json:"sha"`
		Tree      []forge.TreeEntry `json:"tree"`
		Truncated bool              `json:"truncated"`
	}
	err = c.REST(ctx, repository, operation, http.MethodGet, fmt.Sprintf("repos/%s/git/trees/%s?recursive=1", repository, id), nil, &found)
	if err == nil && found.SHA != id {
		err = &Error{Kind: ErrorMalformed, Operation: operation, Detail: "the answer has another tree"}
	}
	return found.Tree, found.Truncated, err
}

// Texts reads blobs by their IDs. It leaves out a binary one, and GitHub can
// cut or change the text of another one, so check each text against its ID.
func (c *Client) Texts(ctx context.Context, repository string, ids []string) (map[string][]byte, error) {
	const operation = "read files"
	query := strings.Builder{}
	query.WriteString("query($owner: String!, $name: String!")
	fields := make([]string, len(ids))
	for i, id := range ids {
		fmt.Fprintf(&query, ", $b%d: GitObjectID!", i)
		fields[i] = fmt.Sprintf("b%d=%s", i, id)
	}
	query.WriteString(") { repository(owner: $owner, name: $name) {")
	for i := range ids {
		fmt.Fprintf(&query, " b%d: object(oid: $b%d) { ... on Blob { text } }", i, i)
	}
	query.WriteString(" } }")
	var data struct {
		Repository map[string]*struct {
			Text *string `json:"text"`
		} `json:"repository"`
	}
	if err := c.graphql(ctx, repository, operation, query.String(), fields, &data); err != nil {
		return nil, err
	}
	texts := map[string][]byte{}
	for i, id := range ids {
		if blob := data.Repository[fmt.Sprintf("b%d", i)]; blob != nil && blob.Text != nil {
			texts[id] = []byte(*blob.Text)
		}
	}
	return texts, nil
}

// Blob reads the exact bytes of one blob.
func (c *Client) Blob(ctx context.Context, repository, id string) ([]byte, error) {
	var found struct {
		// GitHub always answers in base64, which is how Go reads a []byte.
		Content []byte `json:"content"`
	}
	err := c.REST(ctx, repository, "read a file", http.MethodGet, fmt.Sprintf("repos/%s/git/blobs/%s", repository, id), nil, &found)
	return found.Content, err
}
