package fakeforgejo

import (
	"net/http"
	"strconv"
	"strings"
)

type treeEntry struct {
	Path string `json:"path"`
	Mode string `json:"mode"`
	Type string `json:"type"`
	Size int64  `json:"size"`
	SHA  string `json:"sha"`
}

func (s *Server) getTree(w http.ResponseWriter, r *http.Request, repo *Repo) {
	query := r.URL.Query()
	args := []string{"ls-tree", "-z", "-l"}
	if recursive, _ := strconv.ParseBool(query.Get("recursive")); recursive {
		args = append(args, "-r", "-t")
	}
	output, err := repo.gitBytes(append(args, "--end-of-options", r.PathValue("sha"))...)
	if err != nil {
		writeError(w, http.StatusBadRequest, "sha not found ["+r.PathValue("sha")+"]")
		return
	}
	entries := []treeEntry{}
	for line := range strings.SplitSeq(strings.TrimSuffix(string(output), "\x00"), "\x00") {
		about, path, found := strings.Cut(line, "\t")
		if !found {
			continue
		}
		fields := strings.Fields(about)
		size, _ := strconv.ParseInt(fields[3], 10, 64)
		entries = append(entries, treeEntry{Path: path, Mode: fields[0], Type: fields[1], SHA: fields[2], Size: size})
	}
	size := s.TreesPerPage
	if size <= 0 {
		size = 1000
	}
	page, _ := strconv.Atoi(query.Get("page"))
	page = max(page, 1)
	start := min((page-1)*size, len(entries))
	// As in Forgejo, truncated is also true on the last of several pages.
	writeJSON(w, http.StatusOK, map[string]any{
		"sha": r.PathValue("sha"), "tree": entries[start:min(start+size, len(entries))], "page": page, "total_count": len(entries), "truncated": len(entries) > size && start < len(entries),
	})
}

func (s *Server) getBlobs(w http.ResponseWriter, r *http.Request, repo *Repo) {
	if s.NoBlobList {
		writeError(w, http.StatusNotFound, "The target couldn't be found.")
		return
	}
	shas := strings.Split(r.URL.Query().Get("shas"), ",")
	blobs := []map[string]any{}
	for _, sha := range shas[:min(len(shas), s.pageSize())] {
		blob, err := s.blob(repo, sha)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		blobs = append(blobs, blob)
	}
	writeJSON(w, http.StatusOK, blobs)
}

func (s *Server) getBlob(w http.ResponseWriter, r *http.Request, repo *Repo) {
	blob, err := s.blob(repo, r.PathValue("sha"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, blob)
}

func (s *Server) blob(repo *Repo, sha string) (map[string]any, error) {
	content, err := repo.gitBytes("cat-file", "blob", sha)
	if err != nil {
		return nil, err
	}
	size := len(content)
	if s.MaxBlobSize > 0 && size > s.MaxBlobSize {
		content = nil
	}
	return map[string]any{"sha": sha, "size": size, "encoding": "base64", "content": append([]byte{}, content...)}, nil
}
