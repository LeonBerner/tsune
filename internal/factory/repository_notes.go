package factory

import (
	"maps"
	"slices"
)

// notes names each file that does not count. A file that the job does not use never stops it.
func (w *workFiller) notes() []string {
	var notes findings
	broken := func(check func(found *findings)) {
		var found findings
		if check(&found); len(found.first) > 0 {
			notes.add("%s. This job does not use it", found.first[0])
		}
	}
	for _, file := range w.repository.unread {
		notes.add("%s: nothing reads this name%s", ofRepository(file), w.repository.rightName(file))
	}
	for _, name := range slices.Sorted(maps.Keys(w.repository.pipelines)) {
		file := w.repository.pipelines[name]
		pipeline, ok := w.factory.Pipelines[name]
		switch {
		case !ok:
			notes.add("%s does not count, because the factory has no pipeline with this name", ofRepository(file))
		case len(pipeline.Work) == 0:
			notes.add("%s does not count, because the pipeline has no work part", ofRepository(file))
		case name != w.person.Name:
			broken(func(found *findings) { w.repositorySteps(pipeline, found) })
		}
	}
	for _, name := range slices.Sorted(maps.Keys(w.repository.agents)) {
		if !w.usedAgents[name] {
			broken(func(found *findings) { w.repository.agent(name, found) })
		}
	}
	for _, name := range slices.Sorted(maps.Keys(w.repository.skills)) {
		if !w.usedSkills[name] {
			broken(func(found *findings) { w.repository.checkSkill(name, w.personLinks, found) })
		}
	}
	return notes.lines("files")
}
