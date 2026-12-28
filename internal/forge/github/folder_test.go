package github

import (
	"fmt"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/fakegh"
	"github.com/LeonBerner/tsune/internal/forge"
	"github.com/LeonBerner/tsune/internal/forge/forgetest"
)

func TestFolderReadsManyFilesInFewCalls(t *testing.T) {
	github := fakegh.Install(t, "tsune")
	files := map[string]string{".tsune/large/a": strings.Repeat("a", maxQueryBytes), ".tsune/large/b": strings.Repeat("b", maxQueryBytes)}
	for index := range maxQueryFiles + 1 {
		files[fmt.Sprintf(".tsune/many/%03d", index)] = fmt.Sprintf("Größe %d\n", index)
	}
	github.SetRemote(forgetest.RemoteWith(t, files))
	for path, want := range map[string]int{
		".tsune/none":  1,
		".tsune/large": 2 + 2,
		".tsune/many":  2 + 2,
	} {
		before := len(github.Calls())
		_, read, err := New(nil).Folder(t.Context(), repo, "refs/heads/main", path)
		if err != nil {
			t.Fatal(err)
		}
		for name, content := range read {
			if files[path+"/"+name] != string(content) {
				t.Errorf("%s/%s has other content", path, name)
			}
		}
		if calls := len(github.Calls()) - before; calls != want {
			t.Errorf("Folder(%s) read %d files in %d calls, want %d", path, len(read), calls, want)
		}
	}
}

func TestFolderRefusesAListThatGitHubCutOff(t *testing.T) {
	github := fakegh.Install(t, "tsune")
	github.SetRemote(forgetest.RemoteWith(t, map[string]string{".tsune/a": "a", ".tsune/b": "b"}))
	github.SetTreeLimit(1)
	if _, files, err := New(nil).Folder(t.Context(), repo, "main", ".tsune"); !forge.IsPermanent(err) || files != nil {
		t.Fatalf("Folder = %q, %v; want a refusal", files, err)
	}
}

func TestFolderTellsARefusalOfGitHubFromNoAnswer(t *testing.T) {
	github := fakegh.Install(t, "tsune")
	github.SetRemote(forgetest.RemoteWith(t, map[string]string{".tsune/a": "a"}))
	for _, each := range []struct {
		kind, message string
		want          forge.ErrorKind
	}{
		{"NOT_FOUND", "Could not resolve to a Repository with the name 'owner/repo'.", forge.NotFound},
		{"FORBIDDEN", "Resource not accessible by integration", forge.Permanent},
		{"", "Something went wrong while executing your query.", forge.Transient},
		{"RATE_LIMITED", "API rate limit exceeded", forge.RateLimited},
	} {
		github.RefuseGraphQL(each.kind, each.message)
		if _, files, err := New(nil).Folder(t.Context(), repo, "main", ".tsune"); forge.KindOf(err) != each.want || files != nil {
			t.Errorf("%s: Folder = %q, %v of the kind %q; want %q", each.message, files, err, forge.KindOf(err), each.want)
		}
	}
}

func TestFolderHasNoFilesWhenGitHubStopsHalfway(t *testing.T) {
	for _, call := range []string{"git/trees", "GitObjectID", "git/blobs"} {
		github := fakegh.Install(t, "tsune")
		github.SetRemote(forgetest.RemoteWith(t, map[string]string{".tsune/a": "a", ".tsune/binary": "\x00"}))
		github.FailOn(call, "gh: Bad Gateway (HTTP 502)")
		if _, files, err := New(nil).Folder(t.Context(), repo, "main", ".tsune"); !forge.IsTransient(err) || files != nil {
			t.Errorf("without %s: Folder = %q, %v; want a transient error", call, files, err)
		}
	}
}
