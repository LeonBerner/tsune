package contract

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
)

const (
	maxRouteReasonRunes = 300
	maxRouteChecks      = 20
	maxRouteCheckRunes  = 200
	// maxNoteRunes caps the error a pull request shows for a control file, which
	// can quote any name in it.
	maxNoteRunes = 300
)

// Playbook names one of the core skill's playbooks: its file name in
// skills/core/playbooks, without .md.
type Playbook string

// Principle names one of the core skill's principles: its file name in
// skills/core/references/principles, without .md.
type Principle string

// playbooks and principles are the names a route may use, each with the title
// of its file. TestRouteNamesMatchTheCoreSkill holds them to the skill.
var (
	playbooks = map[Playbook]string{
		"authoring-a-skill":   "Authoring a skill",
		"bug-fix":             "Bug fix",
		"feature":             "Feature",
		"formal-verification": "Formal verification",
		"frontend":            "Frontend",
		"investigation":       "Investigation",
		"performance":         "Performance",
		"refactoring":         "Refactoring",
	}
	principles = map[Principle]string{
		"attack-the-premise":       "Attack the premise",
		"back-every-claim":         "Back every claim",
		"decide-and-record":        "Decide and record",
		"end-each-step-in-a-check": "End each step in a check",
		"fix-root-causes":          "Fix root causes",
		"model-the-domain":         "Model the domain",
		"prove-it-works":           "Prove it works",
		"show-the-check-fails":     "Show the check fails",
		"smallest-change":          "Smallest change",
	}
)

func (p Playbook) Title() string { return playbooks[p] }

func (p Principle) Title() string { return principles[p] }

type Route struct {
	Playbook   Playbook    `json:"playbook"`
	Reason     string      `json:"reason"`
	Principles []Principle `json:"principles"`
	Checks     []string    `json:"checks"`
	Screens    []Screen    `json:"screens"`
}

var ErrNoRoute = errors.New("the agent wrote no route.json")

func ReadRoute(control string) (Route, error) {
	body, err := os.ReadFile(filepath.Join(control, RouteFile))
	if errors.Is(err, fs.ErrNotExist) {
		return Route{}, ErrNoRoute
	}
	// The error can reach a pull request, so it leaves out where the
	// control directory is.
	if pathErr := (*fs.PathError)(nil); errors.As(err, &pathErr) {
		return Route{}, fmt.Errorf("route.json cannot be read: %w", pathErr.Err)
	}
	if err != nil {
		return Route{}, err
	}
	return ParseRoute(body)
}

// Whitespace in the reason and in each check collapses to single spaces.
func ParseRoute(body []byte) (Route, error) {
	if len(body) > runnerv1.MaxControlFileBytes {
		return Route{}, fmt.Errorf("route.json is larger than %d KiB", runnerv1.MaxControlFileBytes>>10)
	}
	var route Route
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&route); err != nil {
		return Route{}, fmt.Errorf("route.json is not valid JSON: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return Route{}, errors.New("route.json must hold one JSON object")
	}
	route.Reason = OneLine(route.Reason)
	for i := range route.Checks {
		route.Checks[i] = OneLine(route.Checks[i])
	}
	for i := range route.Screens {
		route.Screens[i].Name = OneLine(route.Screens[i].Name)
	}
	if err := checkRoute(route); err != nil {
		return Route{}, err
	}
	return route, nil
}

func checkRoute(route Route) error {
	if route.Playbook == "" {
		return errors.New("route.json has no playbook")
	}
	if _, known := playbooks[route.Playbook]; !known {
		return fmt.Errorf("route.json has an unknown playbook %q", route.Playbook)
	}
	if route.Reason == "" {
		return errors.New("route.json has no reason")
	}
	if utf8.RuneCountInString(route.Reason) > maxRouteReasonRunes {
		return fmt.Errorf("route.json reason is longer than %d characters", maxRouteReasonRunes)
	}
	for i, principle := range route.Principles {
		if _, known := principles[principle]; !known {
			return fmt.Errorf("route.json has an unknown principle %q", principle)
		}
		if slices.Contains(route.Principles[:i], principle) {
			return fmt.Errorf("route.json names the principle %q twice", principle)
		}
	}
	if len(route.Checks) > maxRouteChecks {
		return fmt.Errorf("route.json has more than %d checks", maxRouteChecks)
	}
	for i, check := range route.Checks {
		if check == "" {
			return fmt.Errorf("route.json check %d is empty", i+1)
		}
		if utf8.RuneCountInString(check) > maxRouteCheckRunes {
			return fmt.Errorf("route.json check %d is longer than %d characters", i+1, maxRouteCheckRunes)
		}
	}
	return CheckScreens(route.Screens)
}

// ReportRoute leaves out the screens, which stay in the pull request.
func ReportRoute(body []byte) runnerv1.Route {
	route, err := ParseRoute(body)
	if err != nil {
		return runnerv1.Route{Invalid: Note(err)}
	}
	report := runnerv1.Route{
		Playbook:      string(route.Playbook),
		PlaybookTitle: playbooks[route.Playbook],
		Reason:        route.Reason,
		Checks:        route.Checks,
	}
	for _, principle := range route.Principles {
		report.Principles = append(report.Principles, runnerv1.RoutePrinciple{Name: string(principle), Title: principles[principle]})
	}
	return report
}

func OneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// Note is why a control file cannot be used, short enough to show.
func Note(err error) string { return clip(err.Error(), maxNoteRunes) }

func clip(text string, n int) string {
	if utf8.RuneCountInString(text) <= n {
		return text
	}
	return string([]rune(text)[:n]) + "…"
}
