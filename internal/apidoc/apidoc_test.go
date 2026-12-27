package apidoc

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

func read(t *testing.T) API {
	t.Helper()
	api, err := Read()
	if err != nil {
		t.Fatal(err)
	}
	return api
}

func TestTheAPIHasEachDeclarationOfTheSources(t *testing.T) {
	declared := regexp.MustCompile(`^(service|message|enum|  rpc) (\w+)`)
	api := read(t)
	got := map[string][]string{"service": namesOf(api.Services), "  rpc": namesOf(api.Methods), "message": namesOf(api.Messages), "enum": namesOf(api.Enums)}
	want := map[string][]string{}
	for _, source := range sources(t) {
		service := ""
		for line := range strings.Lines(source) {
			found := declared.FindStringSubmatch(line)
			switch {
			case found == nil:
				continue
			case found[1] == "service":
				service = found[2]
			case found[1] == "  rpc":
				found[2] = service + "." + found[2]
			}
			want[found[1]] = append(want[found[1]], "tsune.v1."+found[2])
		}
	}
	for _, kind := range []string{"service", "  rpc", "message", "enum"} {
		slices.Sort(got[kind])
		slices.Sort(want[kind])
		if len(want[kind]) == 0 || !slices.Equal(got[kind], want[kind]) {
			t.Errorf("%s: the API has %v, want %v", kind, got[kind], want[kind])
		}
	}
}

func TestTheReaderFindsEachPartOfTheAPIInTheSources(t *testing.T) {
	declared := map[string]string{}
	for _, source := range sources(t) {
		for name, comment := range commentsOf(source) {
			declared[name] = comment
		}
	}
	check := func(comment string, names ...string) {
		t.Helper()
		name := strings.TrimPrefix(strings.Join(names, "."), "tsune.v1.")
		if want, found := declared[name]; !found || comment != want {
			t.Errorf("%s has the comment %q, want %q (in the sources: %v)", name, comment, want, found)
		}
	}
	api := read(t)
	for _, service := range api.Services {
		check(service.Comment, service.Name)
	}
	for _, method := range api.Methods {
		check(method.Comment, method.Name)
	}
	for _, message := range api.Messages {
		check(message.Comment, message.Name)
		oneofs := map[string]string{}
		for _, oneof := range message.Oneofs {
			check(oneof.Comment, message.Name, oneof.Name)
			for _, field := range oneof.Fields {
				oneofs[field] = oneof.Name
			}
		}
		for _, field := range message.Fields {
			if oneof := oneofs[field.Name]; oneof != "" {
				check(field.Comment, message.Name, oneof, field.ProtoName)
			} else {
				check(field.Comment, message.Name, field.ProtoName)
			}
		}
	}
	for _, enum := range api.Enums {
		check(enum.Comment, enum.Name)
		for _, value := range enum.Values {
			check(value.Comment, enum.Name, value.Name)
		}
	}
}

func TestEachMethodSaysWhatItDoesAndWhoCanCallIt(t *testing.T) {
	for _, method := range read(t).Methods {
		if method.Comment == "" {
			t.Errorf("%s has no comment in its .proto file, so tsune api list cannot say what it does", method.Name)
		}
		if strings.HasSuffix(method.Access, "_UNSPECIFIED") || strings.HasSuffix(method.ForgePermission, "_UNSPECIFIED") {
			t.Errorf("%s has the access %s and the permission %s", method.Name, method.Access, method.ForgePermission)
		}
	}
}

func TestAMethodHasTheOptionsOfItsSource(t *testing.T) {
	methods := map[string]Method{}
	for _, method := range read(t).Methods {
		method.Comment = ""
		methods[method.Name] = method
	}
	for _, want := range []Method{
		{"tsune.v1.JobService.CreateJob", "/api/tsune.v1.JobService/CreateJob", "ACCESS_RUN", "FORGE_PERMISSION_WRITE", "tsune.v1.CreateJobRequest", "tsune.v1.CreateJobResponse", false, ""},
		{"tsune.v1.JobService.WatchJobs", "/api/tsune.v1.JobService/WatchJobs", "ACCESS_READ", "FORGE_PERMISSION_READ", "tsune.v1.WatchJobsRequest", "tsune.v1.WatchJobsResponse", true, ""},
		{"tsune.v1.ForgeService.CreateReadToken", "/api/tsune.v1.ForgeService/CreateReadToken", "ACCESS_FORGE", "FORGE_PERMISSION_NOT_NEEDED", "tsune.v1.CreateReadTokenRequest", "tsune.v1.CreateReadTokenResponse", false, ""},
	} {
		if got := methods[want.Name]; got != want {
			t.Errorf("got %+v, want %+v", got, want)
		}
	}
}

func TestAMessageHasItsFieldsWithTheirTypes(t *testing.T) {
	api := read(t)
	field := func(message, name string) Field {
		t.Helper()
		for _, found := range api.Only("tsune.v1." + message).Messages[0].Fields {
			if found.Name == name {
				found.Comment = ""
				return found
			}
		}
		t.Errorf("%s has no field %s", message, name)
		return Field{}
	}
	for message, want := range map[string]Field{
		"GetJobRequest":    {"jobId", "job_id", "string", false, false, ""},
		"ListJobsRequest":  {"states", "states", "tsune.v1.JobState", true, false, ""},
		"CreateJobRequest": {"inputs", "inputs", "map<string, string>", false, false, ""},
		"StatsDay":         {"steps", "steps", "map<string, int32>", false, false, ""},
		"ListJobsResponse": {"doneTotal", "done_total", "int32", false, true, ""},
		"RunEvent":         {"time", "time", "google.protobuf.Timestamp", false, false, ""},
		"GetJobResponse":   {"job", "job", "tsune.v1.Job", false, false, ""},
	} {
		if got := field(message, want.Name); got != want {
			t.Errorf("%s: got %+v, want %+v", message, got, want)
		}
	}
	oneofs := api.Only("tsune.v1.CreateJobRequest").Messages[0].Oneofs
	if len(oneofs) != 1 || oneofs[0].Name != "work" || !slices.Equal(oneofs[0].Fields, []string{"prompt", "issueNumber"}) {
		t.Errorf("CreateJobRequest has the oneofs %+v, want work with prompt and issueNumber", oneofs)
	}
	if oneofs := api.Only("tsune.v1.ListJobsResponse").Messages[0].Oneofs; len(oneofs) != 0 {
		t.Errorf("ListJobsResponse has the oneofs %+v, want none for an optional field", oneofs)
	}
}
