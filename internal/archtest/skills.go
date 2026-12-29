package archtest

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/LeonBerner/tsune/internal/factory"
)

const templateRoot = "templates/playbooks/"

var tsuneOnly = []string{"TSUNE_", "factory/"}

func checkSkills(files map[string][]byte) []string {
	var problems []string
	skills := map[string]string{}
	for _, name := range sortedKeys(files) {
		inTemplate, ok := strings.CutPrefix(name, templateRoot)
		if !ok || !strings.HasPrefix(inTemplate, "skills/") || skipped(name) {
			continue
		}
		skills[inTemplate] = string(files[name])
		if !isBinary(files[name]) {
			problems = append(problems, checkPortable(name, string(files[name]))...)
		}
	}
	for _, problem := range factory.CheckSkills(skills) {
		problems = append(problems, problem.Error())
	}
	return problems
}

func isBinary(content []byte) bool {
	return bytes.IndexByte(content[:min(len(content), 8000)], 0) >= 0
}

func checkPortable(name, content string) []string {
	var problems []string
	for i, line := range strings.Split(content, "\n") {
		for _, word := range tsuneOnly {
			if strings.Contains(line, word) {
				problems = append(problems, fmt.Sprintf("%s:%d mentions %s: a skill must work in any harness, so put Tsune's own rules in the prompts and agents of the factory", name, i+1, word))
			}
		}
	}
	return problems
}
