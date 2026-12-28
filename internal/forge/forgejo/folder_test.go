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

func TestFolderReadsEachPageOfAListAndEachPartOfTheFiles(t *testing.T) {
	files := map[string]string{"a": "", "b": "", "c": "", "z/.tsune/last": "z"}
	for index := range 7 {
		files[fmt.Sprintf("z/.tsune/skills/%d", index)] = fmt.Sprint(index)
	}
	for _, oldServer := range []bool{false, true} {
		server, app := newServer(t)
		server.TreesPerPage, server.MaxResponseItems, server.NoBlobList = 2, 3, oldServer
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
	const docs = `{"sha":"c0","tree":[{"path":"docs","type":"tree","mode":"040000","sha":"d0"}],"total_count":3,"truncated":true}`
	for name, pages := range map[string]map[string]string{
		"a list that ends before its count": {"1": docs, "2": `{"sha":"c0","tree":[],"total_count":3}`},
		"an answer with no text":            {"1": ""},
		"an answer of something else":       {"1": "{}"},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			answer := pages[r.URL.Query().Get("page")]
			if strings.Contains(r.URL.Path, "/git/commits/") {
				answer = `{"sha":"c0"}`
			}
			_, _ = io.WriteString(w, answer)
		}))
		t.Cleanup(server.Close)
		host := New(Options{Host: "forgejo.test", APIURL: server.URL, Token: token, Handle: "tsune"})
		if _, files, err := host.Folder(t.Context(), repo, "main", ".tsune"); err == nil || files != nil {
			t.Errorf("%s: Folder = %q, %v; want an error", name, files, err)
		}
	}
}
