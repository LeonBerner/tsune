package forgetest

import (
	"context"
	"errors"
	"testing"

	"github.com/LeonBerner/tsune/internal/forge"
)

func TestCompareContract(t *testing.T) {
	CompareContract(t, func(t *testing.T) CompareHost {
		return &comparingHost{memoryHost: memoryHost{t: t, forge: New()}, bases: map[int]string{}}
	})
}

type comparingHost struct {
	memoryHost
	remote     string
	bases      map[int]string
	rebaseOnly bool
}

func (h *comparingHost) SetRemote(path string) { h.remote = path }

func (h *comparingHost) AddPullInto(_, base string, _ forge.PRState) int {
	number := len(h.bases) + 1
	h.bases[number] = base
	h.forge.CompareFunc = func(_ context.Context, _ forge.RepoRef, number int, head string) (forge.Comparison, error) {
		if Git(h.t, h.remote, "rev-list", "--no-walk", "--ignore-missing", head) == "" {
			return forge.Comparison{}, notFound("commit " + head)
		}
		found := Compare(h.t, h.remote, h.bases[number], head)
		found.RebaseOnly = h.rebaseOnly
		return found, nil
	}
	return number
}

func (h *comparingHost) AllowOnlyRebase() { h.rebaseOnly = true }

func (h *comparingHost) FailLookups() {
	h.forge.CompareFunc = func(context.Context, forge.RepoRef, int, string) (forge.Comparison, error) {
		return forge.Comparison{}, forge.Classify(forge.Transient, errors.New("bad gateway"))
	}
}
