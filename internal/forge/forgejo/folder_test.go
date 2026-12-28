package forgejo

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/forge"
	"github.com/LeonBerner/tsune/internal/forge/forgetest"
)

func TestFolderReadsEachPageOfAList(t *testing.T) {
	files := map[string]string{"a": "", "b": "", "c": "", "z/.tsune/last": "z"}
	for index := range 7 {
		files[fmt.Sprintf("z/.tsune/skills/%d", index)] = fmt.Sprint(index)
	}
	server, app := newServer(t)
	server.TreesPerPage = 2
	app.Remote = forgetest.RemoteWith(t, files)
	_, read, err := newForge(server).Folder(t.Context(), repo, "refs/heads/main", "z/.tsune")
	if err != nil || len(read) != 8 {
		t.Fatalf("Folder = %q, %v; want 8 files", read, err)
	}
	for path, content := range read {
		if files["z/.tsune/"+path] != string(content) {
			t.Errorf("%s = %q", path, content)
		}
	}
	if _, read, err := newForge(server).Folder(t.Context(), repo, "refs/heads/main", "zz"); err != nil || len(read) > 0 {
		t.Errorf("a folder that no page has = %q, %v", read, err)
	}
}

func TestFolderRefusesAFileThatForgejoDoesNotSend(t *testing.T) {
	server, app := newServer(t)
	server.MaxBlobSize = 3
	app.Remote = forgetest.RemoteWith(t, map[string]string{".tsune/long": "four"})
	if _, files, err := newForge(server).Folder(t.Context(), repo, "main", ".tsune"); !forge.IsPermanent(err) || !strings.Contains(err.Error(), ".tsune/long") || files != nil {
		t.Fatalf("Folder = %q, %v; want an error that names the file", files, err)
	}
}

func TestFolderOfARepositoryThatTheTokenCannotSeeIsNotFound(t *testing.T) {
	server, _ := newServer(t)
	hidden := forge.RepoRef{Host: repo.Host, Owner: "owner", Name: "hidden"}
	if _, files, err := newForge(server).Folder(t.Context(), hidden, "main", ".tsune"); !forge.IsNotFound(err) || files != nil {
		t.Fatalf("Folder = %q, %v; want not found", files, err)
	}
}

func TestFolderIsNeverEmptyBecauseForgejoSentTooLittle(t *testing.T) {
	const commit, docs = `{"sha":"c0"}`, `{"sha":"c0","tree":[{"path":"docs","type":"tree","mode":"040000","sha":"d0"}],"total_count":3,"truncated":true}`
	for name, each := range map[string]struct {
		commit string
		pages  map[string]string
		want   forge.ErrorKind
	}{
		"a list that ends before its count": {commit, map[string]string{"1": docs, "2": `{"sha":"c0","tree":[],"total_count":3}`}, forge.Permanent},
		"a tree with no text":               {commit, map[string]string{"1": ""}, forge.Transient},
		"a tree of something else":          {commit, map[string]string{"1": "{}"}, forge.Transient},
		"a commit with no text":             {"", map[string]string{"1": ""}, forge.Transient},
		"a commit and a tree with no ID":    {"{}", map[string]string{"1": "{}"}, forge.Transient},
		"the page of a proxy":               {"<html>Sign in</html>", nil, forge.Transient},
		"the page of a proxy for the tree":  {commit, map[string]string{"1": "<html>Sign in</html>"}, forge.Transient},
		"an answer over the limit":          {commit, map[string]string{"1": strings.Repeat(" ", maxResponseBytes+1)}, forge.Permanent},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			answer := each.pages[r.URL.Query().Get("page")]
			if strings.Contains(r.URL.Path, "/git/commits/") {
				answer = each.commit
			}
			_, _ = io.WriteString(w, answer)
		}))
		t.Cleanup(server.Close)
		host := New(Options{Host: "forgejo.test", APIURL: server.URL, Token: token, Handle: "tsune"})
		if _, files, err := host.Folder(t.Context(), repo, "main", ".tsune"); forge.KindOf(err) != each.want || files != nil {
			t.Errorf("%s: Folder = %q, %v of the kind %q; want %q", name, files, err, forge.KindOf(err), each.want)
		}
	}
}

func TestFolderTakesA400ForATreeOrAFileAsNoAnswer(t *testing.T) {
	for _, route := range []string{"trees", "blobs"} {
		server, app := newServer(t)
		app.Remote = forgetest.RemoteWith(t, map[string]string{".tsune/a": "a"})
		server.Fail(http.MethodGet, "/repos/owner/app/git/"+route+"/", http.StatusBadRequest, "context deadline exceeded", 1)
		if _, files, err := newForge(server).Folder(t.Context(), repo, "main", ".tsune"); !forge.IsTransient(err) || files != nil {
			t.Errorf("%s: Folder = %q, %v; want a transient error", route, files, err)
		}
	}
}
