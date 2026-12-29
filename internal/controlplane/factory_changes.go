package controlplane

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"connectrpc.com/connect"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/config"
	"github.com/LeonBerner/tsune/internal/factory"
)

const maxFactoryDiffBytes = 1 << 20

// Each process loaded the factory itself (ADR 0016).
var errSplitRoles = errors.New("the control plane runs as processes of separate roles, so a reload would reach only the one that answers: restart them to apply config.yaml and the factory")

func (a pipelineAPI) GetFactoryChanges(context.Context, *connect.Request[tsunev1.GetFactoryChangesRequest]) (*connect.Response[tsunev1.GetFactoryChangesResponse], error) {
	st := a.current.state.Load()
	if st.config.Path() == "" {
		return connect.NewResponse(&tsunev1.GetFactoryChangesResponse{}), nil
	}
	live := st.live.Factory
	if live == nil {
		live = &factory.Factory{}
	}
	response := &tsunev1.GetFactoryChangesResponse{RestartToApply: a.role != RoleAll}
	onDisk, problem := readFactoryOnDisk(st.config)
	if problem != "" {
		response.Problem = problem
		return connect.NewResponse(response), nil
	}
	if response.Files = factoryFileChanges(live.Sources, onDisk.Sources); len(response.Files) == 0 {
		return connect.NewResponse(&tsunev1.GetFactoryChangesResponse{}), nil
	}
	candidate, err := a.engine.Candidate(onDisk.Sources)
	if err == nil {
		err = candidate.Factory.Validate(st.config.Server.EffectiveDefaultPipeline(), st.config.Repositories())
	}
	if err != nil {
		response.Problem = strings.ToValidUTF8(factory.WithoutDirectory(err, st.config.FactoryFolder().Path), "\uFFFD")
		return connect.NewResponse(response), nil
	}
	response.Candidate = candidate.Hash
	response.Pipelines = factory.Touched(live, candidate.Factory)
	return connect.NewResponse(response), nil
}

// readFactoryOnDisk gives a problem for each reader of a page, so it shows no text of the settings.
func readFactoryOnDisk(running config.Config) (onDisk factory.Layers, problem string) {
	folder, err := running.FactoryOnDisk()
	if err != nil {
		return factory.Layers{}, filepath.Base(running.Path()) + " does not load, so Tsune cannot tell which files hold a secret. Run tsune setup check on the machine of the control plane to see why"
	}
	if onDisk, err = factory.ReadLayers(factory.Shipped(), folder); err != nil {
		return factory.Layers{}, strings.ToValidUTF8(factory.PageText(err, folder.Path), "\uFFFD")
	}
	return onDisk, ""
}

func factoryFileChanges(live, candidate map[string]string) []*tsunev1.FactoryFileChange {
	var changes []*tsunev1.FactoryFileChange
	left := maxFactoryDiffBytes
	for _, path := range sortedUnionKeys(live, candidate) {
		before, had := live[path]
		after, has := candidate[path]
		change := &tsunev1.FactoryFileChange{Path: path, Kind: tsunev1.FactoryFileChangeKind_FACTORY_FILE_CHANGE_KIND_CHANGED}
		switch {
		case had && has && before == after:
			continue
		case !had:
			change.Kind = tsunev1.FactoryFileChangeKind_FACTORY_FILE_CHANGE_KIND_ADDED
		case !has:
			change.Kind = tsunev1.FactoryFileChangeKind_FACTORY_FILE_CHANGE_KIND_REMOVED
		}
		diff := strings.ToValidUTF8(factory.UnifiedDiff("live/"+path, "candidate/"+path, before, after), "\uFFFD")
		if len(diff) <= left {
			change.Diff = diff
			left -= len(diff)
		} else {
			change.TooLarge = true
		}
		changes = append(changes, change)
	}
	return changes
}
