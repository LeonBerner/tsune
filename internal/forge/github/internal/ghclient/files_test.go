package ghclient

import (
	"os"
	"path/filepath"
	"testing"
)

func answering(t *testing.T, answer, message string) *Client {
	t.Helper()
	t.Setenv("GH_TOKEN", "fixture")
	directory := t.TempDir()
	for name, body := range map[string]string{"answer": answer, "message": message} {
		if err := os.WriteFile(filepath.Join(directory, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	client := New()
	client.executable = filepath.Join(directory, "gh")
	script := "#!/bin/sh\ncat '" + directory + "/answer'\ncat '" + directory + "/message' >&2\nexit 1\n"
	if err := os.WriteFile(client.executable, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return client
}

const missingP1 = `{"type":"NOT_FOUND","path":["repository","object","p1"]}`

func TestEntriesTakesAnAnswerInWhichOnlyPathsAreMissing(t *testing.T) {
	// The name of a path is in the message, where it can look like a problem of the login or a rate limit.
	client := answering(t, `{"data":{"repository":{"object":{"oid":"c0","p0":{"oid":"b0","type":"blob","mode":33188},"p1":null}}},"errors":[`+missingP1+`]}`,
		"gh: Could not resolve file for path 'authentication/rate limit'.")
	commit, entries, err := client.Entries(t.Context(), "owner/repo", "main", []string{"a", "authentication/rate limit"})
	if err != nil || commit != "c0" || len(entries) != 1 || entries["a"].ID != "b0" {
		t.Fatalf("Entries = %s, %v, %v; want only a", commit, entries, err)
	}
}

func TestEntriesRefusesEachOtherAnswerWithAnError(t *testing.T) {
	const found = `{"repository":{"object":{"oid":"c0","p0":null,"p1":null}}}`
	for name, each := range map[string]struct{ data, errors, kind string }{
		"a mix":                     {found, missingP1 + `,{"type":"SERVICE_UNAVAILABLE","path":["repository","object","p0"]}`, ""},
		"a mix of refusals":         {found, `{"type":"FORBIDDEN","path":["repository","object","p1"]},{"path":["repository"]}`, ""},
		"an error with no type":     {found, `{"path":["repository","object","p1"]}`, ""},
		"another type":              {found, `{"type":"FORBIDDEN","path":["repository","object","p1"]}`, "FORBIDDEN"},
		"a path not asked for":      {found, `{"type":"NOT_FOUND","path":["repository","object","p2"]}`, ""},
		"the commit itself":         {found, `{"type":"NOT_FOUND","path":["repository","object"]}`, ""},
		"an entry that is there":    {`{"repository":{"object":{"oid":"c0","p0":null,"p1":{"oid":"b1","type":"blob","mode":33188}}}}`, missingP1, ""},
		"an entry that is left out": {`{"repository":{"object":{"oid":"c0","p0":null}}}`, missingP1, ""},
		"no commit":                 {`{"repository":{"object":{"p1":null}}}`, missingP1, ""},
		"no data":                   {`null`, missingP1, ""},
		"no repository":             {`{"repository":null}`, `{"type":"NOT_FOUND","path":["repository"]}`, "NOT_FOUND"},
	} {
		client := answering(t, `{"data":`+each.data+`,"errors":[`+each.errors+`]}`, "gh: no")
		commit, entries, err := client.Entries(t.Context(), "owner/repo", "main", []string{"a", "b"})
		failure, _ := err.(*Error)
		if failure == nil || failure.Type != each.kind || commit != "" || entries != nil {
			t.Errorf("%s: Entries = %q, %v, %#v; want an error of the type %q", name, commit, entries, err, each.kind)
		}
	}
}
