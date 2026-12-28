package ghclient

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/LeonBerner/tsune/internal/forge"
)

type queryError struct {
	Type string `json:"type"`
	Path []any  `json:"path"`
}

func (c *Client) graphql(ctx context.Context, repository, operation, query string, fields []string, target any) error {
	data, _, err := c.query(ctx, repository, operation, query, fields)
	if err != nil {
		return err
	}
	return decode(operation, data, target)
}

// query returns the data and the errors of the answer also with an error,
// because GitHub can answer one part of a query and refuse another.
func (c *Client) query(ctx context.Context, repository, operation, query string, fields []string) (json.RawMessage, []queryError, error) {
	if err := validRepository(repository); err != nil {
		return nil, nil, err
	}
	owner, name, _ := strings.Cut(repository, "/")
	args := []string{"api", "graphql", "--method", "POST", "-f", "query=" + query, "-f", "owner=" + owner, "-f", "name=" + name}
	for _, field := range fields {
		args = append(args, "-f", field)
	}
	output, err := c.run(ctx, repository, operation, nil, args...)
	var answer struct {
		Data   json.RawMessage `json:"data"`
		Errors []queryError    `json:"errors"`
	}
	malformed := decode(operation, output, &answer)
	if err == nil {
		return answer.Data, answer.Errors, malformed
	}
	var failure *Error
	if malformed == nil && errors.As(err, &failure) {
		failure.Type = refusalType(answer.Errors)
	}
	return answer.Data, answer.Errors, err
}

// refusalType is empty for errors that differ, and for a NOT_FOUND of something
// inside a repository that GitHub found.
func refusalType(failures []queryError) string {
	if len(failures) == 0 {
		return ""
	}
	for _, failure := range failures {
		if failure.Type != failures[0].Type || failure.Type == "NOT_FOUND" && len(failure.Path) != 1 {
			return ""
		}
	}
	return failures[0].Type
}

// commit is empty when ref names no commit.
func (c *Client) Blobs(ctx context.Context, repository, ref string, paths []string) (commit string, blobs map[string]string, err error) {
	commit, entries, err := c.Entries(ctx, repository, ref, paths)
	if err != nil || commit == "" {
		return "", nil, err
	}
	blobs = map[string]string{}
	for path, entry := range entries {
		if entry.Type == "blob" {
			blobs[path] = entry.ID
		}
	}
	return commit, blobs, nil
}

// Entries leaves out a path that the commit does not have. commit is empty when
// ref names no commit.
func (c *Client) Entries(ctx context.Context, repository, ref string, paths []string) (commit string, entries map[string]forge.TreeEntry, err error) {
	const operation = "read tree entries"
	query := strings.Builder{}
	query.WriteString("query($owner: String!, $name: String!, $ref: String!")
	fields := []string{"ref=" + ref}
	for i, path := range paths {
		fmt.Fprintf(&query, ", $p%d: String!", i)
		fields = append(fields, fmt.Sprintf("p%d=%s", i, path))
	}
	query.WriteString(") { repository(owner: $owner, name: $name) { object(expression: $ref) { ... on Commit { oid")
	for i := range paths {
		fmt.Fprintf(&query, " p%d: file(path: $p%d) { oid type mode }", i, i)
	}
	query.WriteString(" } } } }")
	var data struct {
		Repository *struct {
			Object map[string]json.RawMessage `json:"object"`
		} `json:"repository"`
	}
	answer, failures, err := c.query(ctx, repository, operation, query.String(), fields)
	if err != nil && len(failures) == 0 {
		return "", nil, err
	}
	if malformed := decode(operation, answer, &data); malformed != nil {
		return "", nil, cmp.Or(err, malformed)
	}
	// GitHub gives an error for each path that the commit does not have.
	if err != nil && (data.Repository == nil || !onlyMissing(failures, data.Repository.Object, len(paths))) {
		return "", nil, err
	}
	if data.Repository == nil || data.Repository.Object["oid"] == nil {
		return "", nil, nil
	}
	object := data.Repository.Object
	if err := decode(operation, object["oid"], &commit); err != nil {
		return "", nil, err
	}
	entries = map[string]forge.TreeEntry{}
	for i, path := range paths {
		var entry *struct {
			OID  string `json:"oid"`
			Type string `json:"type"`
			Mode int    `json:"mode"`
		}
		if found := object[fmt.Sprintf("p%d", i)]; found != nil {
			if err := decode(operation, found, &entry); err != nil {
				return "", nil, err
			}
		}
		if entry != nil {
			entries[path] = forge.TreeEntry{Path: path, Type: entry.Type, Mode: fmt.Sprintf("%06o", entry.Mode), ID: entry.OID}
		}
	}
	return commit, entries, nil
}

func onlyMissing(failures []queryError, object map[string]json.RawMessage, paths int) bool {
	asked := map[string]bool{}
	for i := range paths {
		asked[fmt.Sprintf("p%d", i)] = true
	}
	for _, failure := range failures {
		if failure.Type != "NOT_FOUND" || len(failure.Path) != 3 || failure.Path[0] != "repository" || failure.Path[1] != "object" {
			return false
		}
		name, _ := failure.Path[2].(string)
		if !asked[name] || string(object[name]) != "null" {
			return false
		}
	}
	return object["oid"] != nil
}

func (c *Client) File(ctx context.Context, repository, commit, path string) (text []byte, found bool, err error) {
	const operation = "read file"
	const query = "query($owner: String!, $name: String!, $expression: String!) { repository(owner: $owner, name: $name) { object(expression: $expression) { ... on Blob { oid text isTruncated } } } }"
	var data struct {
		Repository *struct {
			Object *struct {
				OID         string  `json:"oid"`
				Text        *string `json:"text"`
				IsTruncated bool    `json:"isTruncated"`
			} `json:"object"`
		} `json:"repository"`
	}
	if err := c.graphql(ctx, repository, operation, query, []string{"expression=" + commit + ":" + path}, &data); err != nil {
		return nil, false, err
	}
	if data.Repository == nil || data.Repository.Object == nil || data.Repository.Object.OID == "" {
		return nil, false, nil
	}
	blob := data.Repository.Object
	switch {
	case blob.Text == nil:
		return nil, true, fmt.Errorf("%s at %s is not text", path, commit)
	case blob.IsTruncated:
		return nil, true, fmt.Errorf("%s at %s is too large to read", path, commit)
	}
	return []byte(*blob.Text), true, nil
}
