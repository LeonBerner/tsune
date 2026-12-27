package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/api/tsune/revision"
	"github.com/LeonBerner/tsune/internal/apidoc"
	"github.com/LeonBerner/tsune/internal/platform/termtext"
)

func readAPI(t *testing.T) apidoc.API {
	t.Helper()
	api, err := apidoc.Read()
	if err != nil {
		t.Fatal(err)
	}
	return api
}

func TestTheListHasEachMethodOfTheAPI(t *testing.T) {
	useClientRevision(t, revision.Side{Revision: 40, OldestAccepted: 30})
	api := readAPI(t)

	text := runCommand(t, "api", "list")
	lines := strings.Split(strings.TrimSuffix(text.stdout, "\n"), "\n")
	if text.code != 0 || text.stderr != "" || len(lines) != len(api.Methods)+3 || lines[0] != "API revision 40" {
		t.Fatalf("got %+v, want the revision, a header and %d methods", text, len(api.Methods))
	}
	for i, method := range api.Methods {
		if cells := strings.Fields(lines[i+3]); len(cells) < 4 || cells[0] != apidoc.ShortName(method.Name) {
			t.Errorf("the line is %q, want %s with its access, its permission and a text", lines[i+3], method.Name)
		}
	}
	for _, want := range [][]string{
		{"JobService.CreateJob", "run", "write", "Starts a job."},
		{"JobService.GetJob", "read", "read", "Returns everything about one job."},
		{"TokenService.RevokeToken", "admin", "-", "Ends a token for good."},
		{"ForgeService.CreateReadToken", "forge", "-", "Makes a forge token that only reads one repository."},
	} {
		if !slices.ContainsFunc(lines, func(line string) bool { return strings.Join(strings.Fields(line), " ") == strings.Join(want, " ") }) {
			t.Errorf("no line has %q", want)
		}
	}

	got := runCommand(t, "api", "list", "--json")
	requireJSONLayout(t, got.stdout)
	var answer struct {
		APIRevision int
		Methods     []apidoc.Method
	}
	if err := json.Unmarshal([]byte(got.stdout), &answer); err != nil || answer.APIRevision != 40 || !slices.Equal(answer.Methods, api.Methods) {
		t.Errorf("the JSON has the revision %d and %d methods (%v), want 40 and each whole method", answer.APIRevision, len(answer.Methods), err)
	}
}

func TestEachPartOfTheAPICanBeDescribed(t *testing.T) {
	api := readAPI(t)
	describe := func(name string, texts ...string) {
		t.Helper()
		short := apidoc.ShortName(name)
		text := runCommand(t, "api", "describe", short)
		if text.code != 0 || text.stderr != "" || !strings.HasPrefix(text.stdout, "API revision ") || !strings.Contains(text.stdout, "\n\n"+short+"\n") {
			t.Fatalf("tsune api describe %s gives %+v", short, text)
		}
		for _, want := range texts {
			if !strings.Contains(unindented(text.stdout), want) {
				t.Errorf("tsune api describe %s does not have %q", short, want)
			}
		}
		got := runCommand(t, "api", "describe", name, "--json")
		if got.code != 0 || got.stderr != "" {
			t.Fatalf("tsune api describe %s --json gives %+v", name, got)
		}
		requireJSONLayout(t, got.stdout)
		want, err := json.Marshal(apiDescription{clientRevision.Revision, api.Only(name)})
		if err != nil {
			t.Fatal(err)
		}
		requireJSON(t, got.stdout, json.RawMessage(want))
	}
	for _, service := range api.Services {
		describe(service.Name, service.Comment)
	}
	for _, method := range api.Methods {
		describe(method.Name, method.Comment, method.Path, "\nRequest: "+apidoc.ShortName(method.Request)+"\n")
	}
	for _, message := range api.Messages {
		texts := []string{message.Comment}
		for _, field := range message.Fields {
			texts = append(texts, "\n"+field.Name+"  ", field.Comment)
		}
		for _, oneof := range message.Oneofs {
			texts = append(texts, strings.Join(oneof.Fields, ", ")+": "+oneof.Comment)
		}
		describe(message.Name, texts...)
	}
	for _, enum := range api.Enums {
		texts := []string{enum.Comment}
		for _, value := range enum.Values {
			texts = append(texts, "\n"+value.Name+" = ", value.Comment)
		}
		describe(enum.Name, texts...)
	}
}

func unindented(text string) string {
	lines := strings.Split(text, "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	return strings.Join(lines, "\n")
}

func TestADescriptionAsText(t *testing.T) {
	useClientRevision(t, revision.Side{Revision: 40, OldestAccepted: 30})
	for name, want := range map[string]string{
		"SignIn":           "\n  Access:           public\n  Forge permission: not needed\n  Path:             /api/tsune.v1.IdentityService/SignIn\n\nRequest: SignInRequest\n",
		"DeleteJob":        "\n  It fails with these codes:\n  - NOT_FOUND when no job has that ID\n",
		"WatchJobs":        "\nResponse, as a stream: WatchJobsResponse\n",
		"CreateJobRequest": "\n  At most one of prompt, issueNumber: work is what the job does.\n",
		"ListJobsRequest":  "\n  states  repeated JobState\n    states ",
		"ListJobsResponse": "\n  doneTotal  optional int32\n    done_total ",
		"RunEvent":         "\n  time  google.protobuf.Timestamp\n",
		"JobState":         "\n  JOB_STATE_DONE = 5\n    JOB_STATE_DONE means the job ended well.\n",
		"TokenRole":        "\n  TOKEN_ROLE_FORGE = 4\n",
		"GetServer":        "API revision 40\n\nServerService.GetServer\n  GetServer says ",
	} {
		if got := runCommand(t, "api", "describe", name); !strings.Contains(got.stdout, want) {
			t.Errorf("tsune api describe %s gives %q, want %q in it", name, got.stdout, want)
		}
	}
}

func TestAnUnknownNameIsNotFoundAndNamesTheNearOnes(t *testing.T) {
	for name, near := range map[string]string{"GetJbo": "Near names: JobService.GetJob", "JobStat": "JobState", "zzzzzzzz": "tsune api list"} {
		text := runCommand(t, "api", "describe", name)
		requireTextError(t, text, 3)
		message := requireError(t, runCommand(t, "api", "describe", name, "--json"), 3, "not_found")
		for _, said := range []string{text.stderr, message} {
			if !strings.Contains(said, name) || !strings.Contains(said, near) {
				t.Errorf("tsune api describe %s says %q, want the name and %q", name, said, near)
			}
		}
	}
	if said := runCommand(t, "api", "describe", "zzzzzzzz").stderr; strings.Contains(said, "Near names") {
		t.Errorf("a name with nothing near says %q", said)
	}
	requireTextError(t, runCommand(t, "api", "describe", hostile), 3)
}

func TestANameThatFitsTwoThingsIsWrongUse(t *testing.T) {
	api := apidoc.API{Methods: []apidoc.Method{{Name: "tsune.v1.A.Get"}, {Name: "tsune.v1.B.Get"}}}
	_, err := onlyName(api, "Get")
	if kind := kindOf(t.Context(), rootForTests(), true, err); kind != usage || !strings.Contains(err.Error(), "tsune.v1.A.Get\n  tsune.v1.B.Get") {
		t.Errorf("err = %v of the kind %v, want exit code 2 and both names", err, kind)
	}
}

func TestADescriptionNeedsOneName(t *testing.T) {
	for _, args := range [][]string{{}, {""}, {"GetJob", "ListJobs"}} {
		call := append([]string{"api", "describe"}, args...)
		requireTextError(t, runCommand(t, call...), 2)
		requireError(t, runCommand(t, append(call, "--json")...), 2, "usage")
	}
}

func TestTheAPIIsDescribedWithNoServerAndNoSettings(t *testing.T) {
	server := recordCalls(t, http.NotFoundHandler())
	t.Setenv("TSUNE_URL", server.URL)
	t.Setenv("TSUNE_TOKEN", secretToken)
	t.Chdir(t.TempDir())
	gone, broken := filepath.Join(t.TempDir(), "gone"), t.TempDir()
	writeConfigFile(t, broken, ".tsune/config.yaml", "server: [")
	for _, home := range []string{"", gone, broken} {
		t.Setenv("HOME", home)
		for _, args := range [][]string{{"list"}, {"describe", "GetJob"}, {"describe", "nosuch"}} {
			for _, form := range textAndJSON {
				got := runCommand(t, slices.Concat([]string{"api"}, args, form)...)
				if want := map[string]int{"nosuch": 3}[args[len(args)-1]]; got.code != want {
					t.Errorf("tsune api %q %q with the home %q gives %+v, want exit code %d", args, form, home, got, want)
				}
			}
		}
	}
	if calls := server.seen(); len(calls) != 0 {
		t.Errorf("the commands called the server: %v", calls)
	}
	if _, err := os.Stat(gone); !os.IsNotExist(err) || len(regularFiles(t, ".")) != 0 || len(regularFiles(t, broken)) != 1 {
		t.Errorf("the commands made files, or the home folder (%v)", err)
	}
}

func TestTheAPIFitsATerminal(t *testing.T) {
	api := readAPI(t)
	fits := func(columns int, print func(io.Writer)) string {
		t.Helper()
		var out strings.Builder
		print(&out)
		for line := range strings.Lines(out.String()) {
			if width := termtext.Width(strings.TrimSuffix(line, "\n")); width > columns {
				t.Errorf("with %d columns, a line has %d: %q", columns, width, line)
			}
		}
		return out.String()
	}
	for columns, header := range map[int][]string{50: {"METHOD", "WHAT", "IT", "DOES"}, 60: {"METHOD", "ACCESS", "WHAT", "IT", "DOES"}, 80: {"METHOD", "ACCESS", "FORGE", "WHAT", "IT", "DOES"}} {
		list := fits(columns, func(out io.Writer) { printMethods(out, api.Methods, columns) })
		if first, _, _ := strings.Cut(list, "\n"); !slices.Equal(strings.Fields(first), header) || !strings.Contains(list, "\nAutomationService.CreateAutomation ") {
			t.Errorf("with %d columns, the list is %.200q, want the header %q and whole names", columns, list, header)
		}
	}
	fits(60, func(out io.Writer) { apiSheet{out, 60}.describe(api.Only("tsune.v1.WatchJobsResponse")) })
	fits(60, func(out io.Writer) { apiSheet{out, 60}.describe(api.Only("tsune.v1.JobState")) })
}

func TestTheHelpShowsACallWithCurl(t *testing.T) {
	path := readAPI(t).Only("tsune.v1.JobService.GetJob").Methods[0].Path
	help := runCommand(t, "api", "--help").stdout
	for _, want := range []string{"curl ", "list of processes", "$TSUNE_URL" + path + `"`, "Bearer $TSUNE_TOKEN"} {
		if !strings.Contains(help, want) || !strings.Contains(readCommandsPage(t), want) {
			t.Errorf("the help and docs/commands.md do not both have %q", want)
		}
	}
}
