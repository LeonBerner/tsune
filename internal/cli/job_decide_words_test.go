package cli

import (
	"fmt"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/terminaltest"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const wordsOfDecisions = "testdata/decision-words.txt"

type sayings struct {
	t     *testing.T
	lines strings.Builder
}

func (s *sayings) add(what, url, terminal string, got commandRun) {
	text := fmt.Sprintf("exit code %d\n", got.code)
	for _, stream := range [][2]string{{"terminal", terminaltest.PlainLines(terminal)}, {"stdout", got.stdout}, {"stderr", got.stderr}} {
		for line := range strings.Lines(strings.ReplaceAll(stream[1], url, "http://plane")) {
			text += fmt.Sprintf("%s: %q\n", stream[0], line)
		}
	}
	fmt.Fprintf(&s.lines, "=== %s\n%s\n", what, text)
}

func (s *sayings) says(what string, page *tsunev1.GetJobResponse, arrange func(*decisionsPlane), args ...string) {
	plane := decisionsOf(page)
	if arrange != nil {
		arrange(plane)
	}
	url := plane.serve(s.t).URL
	s.add(what, url, "", decideAt(s.t, url, args...))
}

func (s *sayings) asks(what string, page *tsunev1.GetJobResponse, typed string, meanwhile *tsunev1.GetJobResponse, args ...string) {
	plane := decisionsOf(page)
	url := plane.serve(s.t).URL
	person := askedPerson{columns: roomy, typed: typed}
	if meanwhile != nil {
		person.whenAsked = func() { plane.becomes(meanwhile) }
	}
	got, screen := person.decides(s.t, url, args...)
	s.add(what, url, screen, got)
}

func decidedBy(who string, decision tsunev1.GateDecision, state tsunev1.JobState) *tsunev1.GetJobResponse {
	page := atAGateToDecide()
	page.Job.State, page.Job.Group = state, inWorking
	page.Job.Gate.Decision, page.Job.Gate.DecidedBy, page.Job.Gate.DecidedAt = decision, who, timestamppb.New(startedAt)
	page.Job.Gate.RunId = ""
	return page
}

func TestTheWordsOfTheCommandsThatDecideStayAsTheyAre(t *testing.T) {
	s := &sayings{t: t}
	cases := decisionCases()
	for _, name := range slices.Sorted(maps.Keys(cases)) {
		call := cases[name]
		s.asks(name+", yes", call.page(), "y\n", nil, call.args()...)
		s.asks(name+", no", call.page(), "n\n", nil, call.args()...)
		s.asks(name+", and the job moves on", call.page(), "y\n", call.moved(), call.args()...)
		s.says(name+" --yes", call.page(), nil, call.args("--yes")...)
		s.says(name+" --yes --json", call.page(), nil, call.args("--yes", "--json")...)
		s.says(name+", and the answer gets lost", call.page(), func(plane *decisionsPlane) {
			plane.afterwork = func(http.ResponseWriter, *http.Request) bool { return false }
		}, call.args("--yes")...)
		unnamed := call.page()
		unnamed.Runs = nil
		if unnamed.Job.Gate != nil {
			unnamed.Job.Gate.RunId = ""
		}
		if unnamed.Job.HeldPush != nil {
			unnamed.Job.HeldPush.RunId = ""
		}
		s.says(name+" with no name", unnamed, nil, call.args("--yes")...)
		noWayBack := atAGate()
		noWayBack.Job.Gate.SendBackTo = ""
		for _, other := range []struct {
			name string
			page *tsunev1.GetJobResponse
		}{
			{"a running job", jobIn(jobID, stateRunning, inWorking)}, {"a gate with no way back", noWayBack}, {"a gate that takes no approval", atAGateThatTakesNoApproval()},
			{"a judged pull request", judgedJob()}, {"a held push", heldJob()}, {"a failed job", failedJob()},
		} {
			if name == "held push" && other.name == "a failed job" || other.page.Job.State == call.page().Job.State && other.name != "a gate with no way back" && other.name != "a gate that takes no approval" {
				continue
			}
			s.says(name+" at "+other.name, other.page, nil, call.args("--yes")...)
		}
	}
	for _, name := range atGate {
		people := []string{"bea"}
		if name == "approve" {
			people = append(people, "", "be\x1b[2Ja")
		}
		for _, who := range people {
			for _, test := range []struct {
				decision tsunev1.GateDecision
				state    tsunev1.JobState
			}{
				{tsunev1.GateDecision_GATE_DECISION_APPROVED, stateRunning}, {tsunev1.GateDecision_GATE_DECISION_DENIED, stateCancelled},
				{tsunev1.GateDecision_GATE_DECISION_SENT_BACK, stateQueued}, {tsunev1.GateDecision_GATE_DECISION_TIMED_OUT, stateCancelled}, {tsunev1.GateDecision(99), stateRunning},
			} {
				s.asks(fmt.Sprintf("%s, and %q decides %d", name, who, test.decision), atAGateToDecide(), "y\n", decidedBy(who, test.decision, test.state), cases[name].args()...)
			}
		}
	}

	want, err := os.ReadFile(wordsOfDecisions)
	if err != nil {
		t.Fatal(err)
	}
	got, before := strings.Split(s.lines.String(), "=== "), strings.Split(string(want), "=== ")
	if len(got) != len(before) {
		t.Errorf("there are %d situations, want the %d of %s", len(got)-1, len(before)-1, wordsOfDecisions)
	}
	for i := range min(len(got), len(before)) {
		if got[i] != before[i] {
			t.Errorf("the commands say\n%s\nand before they said\n%s", got[i], before[i])
		}
	}
}
