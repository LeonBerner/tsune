package controlplane

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/LeonBerner/tsune/internal/factory"
)

var errReloadInvalid = errors.New("invalid reload")

type ReloadResult struct {
	Changed       []string
	RestartNeeded []string
	Warnings      []string
}

func invalidReload(err error) error {
	return fmt.Errorf("%w: %w", errReloadInvalid, err)
}

// If anything in the new config or factory is invalid, nothing changes.
func (s *Server) Reload(ctx context.Context) (ReloadResult, error) {
	s.reloadMu.Lock()
	defer s.reloadMu.Unlock()

	prev := s.state()
	if prev.config.Path() == "" {
		return ReloadResult{}, invalidReload(errors.New("control plane was not started from a configuration file"))
	}

	nextConfig, err := prev.config.LoadAgain()
	if err != nil {
		return ReloadResult{}, invalidReload(err)
	}
	if nextConfig, err = nameAccount(ctx, nextConfig, prev.config); err != nil {
		return ReloadResult{}, invalidReload(err)
	}

	restartNeeded := keepUntilRestart(prev.config, &nextConfig)
	invalid := invalidReload
	if s.outside.ownRunner.name != "" {
		kept, err := nextConfig.KeepOwnPaths(prev.config, s.closedToSteps)
		if len(kept) > 0 {
			restartNeeded = append(restartNeeded, kept...)
			invalid = func(err error) error {
				return invalidReload(fmt.Errorf("%w; only a restart changes %s, so this reload keeps the old value", err, strings.Join(kept, " and ")))
			}
		}
		if err != nil {
			return ReloadResult{}, invalid(err)
		}
	}
	folder := nextConfig.FactoryFolder()
	if err := folder.CheckPlaces(); err != nil {
		err = fmt.Errorf("load factory: %w", err)
		if nextConfig.WrittenFactoryFolder().CheckPlaces() == nil {
			err = fmt.Errorf("%w. Only the running Tsune still uses this path, so restart Tsune to use the new settings", err)
		}
		return ReloadResult{}, invalidReload(err)
	}
	nextFactory, err := factory.LoadFor(folder, nextConfig.Server.EffectiveDefaultPipeline(), nextConfig.Repositories())
	if err != nil {
		return ReloadResult{}, invalid(fmt.Errorf("load factory: %w", err))
	}

	next, err := s.states.make(ctx, nextConfig, nextFactory)
	if err != nil {
		return ReloadResult{}, invalid(err)
	}
	changed, restarts := compare(prev, next)
	// A poller that nothing changed runs on.
	if restarts&restartLinear == 0 {
		next.linear = prev.linear
	}
	if restarts&restartGitHubIssues == 0 {
		next.githubIssues = prev.githubIssues
	}
	if restarts&restartForgejoIssues == 0 {
		next.forgejoIssues = prev.forgejoIssues
	}
	s.current.set(next)
	s.projects.lookups.cache.clear()
	for restarted, changed := range map[pollers]chan struct{}{
		restartLinear:        s.linearChanged,
		restartGitHubIssues:  s.githubIssuesChanged,
		restartForgejoIssues: s.forgejoIssuesChanged,
	} {
		if restarts&restarted != 0 {
			notify(changed)
		}
	}

	fmt.Fprintf(s.log, "tsune: %s\n", nextFactory.Folder.Summary())
	result := ReloadResult{Changed: changed, RestartNeeded: restartNeeded}
	if warning := nextFactory.Folder.Warning(); warning != "" {
		result.Warnings = append(result.Warnings, warning)
	}
	return result, nil
}

func diffFactory(prev, next *factory.Factory) []string {
	var changed []string
	if prev == nil {
		prev = &factory.Factory{}
	}
	if next == nil {
		next = &factory.Factory{}
	}

	for _, name := range sortedUnionKeys(prev.Pipelines, next.Pipelines) {
		oldPipeline, hadOld := prev.Pipelines[name]
		newPipeline, hasNew := next.Pipelines[name]
		switch {
		case !hadOld && hasNew:
			changed = append(changed, "pipeline added: "+name)
		case hadOld && !hasNew:
			changed = append(changed, "pipeline removed: "+name)
		case !oldPipeline.Equal(newPipeline):
			changed = append(changed, "pipeline updated: "+name)
		}
	}

	for _, name := range sortedUnionKeys(prev.Agents, next.Agents) {
		oldAgent, hadOld := prev.Agents[name]
		newAgent, hasNew := next.Agents[name]
		fileKey := "agents/" + name + ".md"
		switch {
		case !hadOld && hasNew:
			changed = append(changed, "agent added: "+name)
		case hadOld && !hasNew:
			changed = append(changed, "agent removed: "+name)
		case !reflect.DeepEqual(oldAgent, newAgent) || prev.Files[fileKey] != next.Files[fileKey]:
			changed = append(changed, "agent updated: "+name)
		}
	}

	for _, kind := range []struct {
		label      string
		prev, next map[string]string
	}{
		{"prompt", filterPrefix(prev.Files, "prompts/"), filterPrefix(next.Files, "prompts/")},
		{"script", filterPrefix(prev.Files, "scripts/"), filterPrefix(next.Files, "scripts/")},
		{"skill file", filterPrefix(prev.Files, "skills/"), filterPrefix(next.Files, "skills/")},
	} {
		for _, name := range sortedUnionKeys(kind.prev, kind.next) {
			oldBody, hadOld := kind.prev[name]
			newBody, hasNew := kind.next[name]
			switch {
			case !hadOld && hasNew:
				changed = append(changed, kind.label+" added: "+name)
			case hadOld && !hasNew:
				changed = append(changed, kind.label+" removed: "+name)
			case oldBody != newBody:
				changed = append(changed, kind.label+" updated: "+name)
			}
		}
	}

	if !reflect.DeepEqual(prev.Prices, next.Prices) {
		changed = append(changed, "prices updated")
	}

	prevAutomations := indexAutomations(prev.Automations)
	nextAutomations := indexAutomations(next.Automations)
	for _, name := range sortedUnionKeys(prevAutomations, nextAutomations) {
		oldAuto, hadOld := prevAutomations[name]
		newAuto, hasNew := nextAutomations[name]
		switch {
		case !hadOld && hasNew:
			changed = append(changed, "automation added: "+name)
		case hadOld && !hasNew:
			changed = append(changed, "automation removed: "+name)
		case !reflect.DeepEqual(oldAuto, newAuto):
			changed = append(changed, "automation updated: "+name)
		}
	}

	return changed
}

func indexAutomations(list []factory.Automation) map[string]factory.Automation {
	indexed := make(map[string]factory.Automation, len(list))
	for _, item := range list {
		indexed[item.Name] = item
	}
	return indexed
}

func filterPrefix(files map[string]string, prefix string) map[string]string {
	filtered := map[string]string{}
	for path, body := range files {
		if name, ok := strings.CutPrefix(path, prefix); ok {
			filtered[name] = body
		}
	}
	return filtered
}

func sortedUnionKeys[V any](a, b map[string]V) []string {
	seen := make(map[string]bool, len(a)+len(b))
	for key := range a {
		seen[key] = true
	}
	for key := range b {
		seen[key] = true
	}
	keys := make([]string, 0, len(seen))
	for key := range seen {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
