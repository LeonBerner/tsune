package apidoc

import (
	"slices"
	"testing"
)

func TestANameIsFoundInEachFormThatAPersonSees(t *testing.T) {
	api := read(t)
	for name, want := range map[string]string{
		"tsune.v1.JobService.GetJob":      "tsune.v1.JobService.GetJob",
		"JobService.GetJob":               "tsune.v1.JobService.GetJob",
		"GetJob":                          "tsune.v1.JobService.GetJob",
		"JobService/GetJob":               "tsune.v1.JobService.GetJob",
		"tsune.v1.JobService/GetJob":      "tsune.v1.JobService.GetJob",
		"/api/tsune.v1.JobService/GetJob": "tsune.v1.JobService.GetJob",
		"JobService":                      "tsune.v1.JobService",
		"Job":                             "tsune.v1.Job",
		"tsune.v1.JobState":               "tsune.v1.JobState",
	} {
		if got := api.Find(name); !slices.Equal(got, []string{want}) {
			t.Errorf("%s names %v, want %s", name, got, want)
		}
	}
	for _, name := range []string{"Service.GetJob", "getjob", "ob", "nosuch", "runner.v1.RunRequest"} {
		if got := api.Find(name); len(got) != 0 {
			t.Errorf("%s names %v, want nothing", name, got)
		}
	}
}

func TestAFullNameNamesOneThing(t *testing.T) {
	api := read(t)
	for _, name := range api.names() {
		if got := api.Find(name); !slices.Equal(got, []string{name}) {
			t.Errorf("%s names %v", name, got)
		}
	}
}

func TestAShortNameCanNameTwoThings(t *testing.T) {
	api := API{Methods: []Method{{Name: "tsune.v1.A.Get"}, {Name: "tsune.v1.B.Get"}}, Messages: []Message{{Name: "tsune.v1.Get"}, {Name: "tsune.v1.Forget"}}}
	if got := api.Find("Get"); !slices.Equal(got, []string{"tsune.v1.A.Get", "tsune.v1.B.Get", "tsune.v1.Get"}) {
		t.Errorf("Get names %v, want each of the three", got)
	}
	if got := api.Find("B.Get"); !slices.Equal(got, []string{"tsune.v1.B.Get"}) {
		t.Errorf("B.Get names %v", got)
	}
}

func TestANearNameIsOneThatAPersonCanHaveMeant(t *testing.T) {
	api := read(t)
	for name, want := range map[string]string{
		"getjob":                    "JobService.GetJob",
		"GetJbo":                    "JobService.GetJob",
		"GetJobs":                   "JobService.GetJob",
		"JobServce.GetJob":          "JobService.GetJob",
		"tsune.v1.JobServce.GetJob": "JobService.GetJob",
		"TokenService.GetJob":       "JobService.GetJob",
		"JOB_STATE_WAITING":         "JobState",
		"create_automation":         "AutomationService.CreateAutomation",
		"ListRuners":                "RunnerService.ListRunners",
	} {
		if got := api.Near(name); !slices.Contains(got, want) || len(got) > maxNear {
			t.Errorf("near %s are %v, want %s and at most %d", name, got, want, maxNear)
		}
	}
	for _, name := range []string{"", ".", "zzzzzzzz", "tsune.v1."} {
		if got := api.Near(name); len(got) != 0 {
			t.Errorf("near %q are %v, want nothing", name, got)
		}
	}
}

func TestTheNearestNameIsFirst(t *testing.T) {
	api := API{Enums: []Enum{{Name: "tsune.v1.JobSort"}, {Name: "tsune.v1.JobStateReason"}, {Name: "tsune.v1.JobState"}}}
	if got := api.Near("JobStat"); !slices.Equal(got, []string{"JobState", "JobSort", "JobStateReason"}) {
		t.Errorf("near JobStat are %v", got)
	}
}

func TestAMethodComesWithItsRequestAndItsResponse(t *testing.T) {
	api := read(t)
	for name, want := range map[string][]string{
		"tsune.v1.JobService.GetJob": {"tsune.v1.JobService.GetJob", "tsune.v1.GetJobRequest", "tsune.v1.GetJobResponse"},
		"tsune.v1.RunService":        {"tsune.v1.RunService", "tsune.v1.RunService.ListRunEvents", "tsune.v1.RunService.GetRunOutput", "tsune.v1.RunService.GetRunPatch"},
		"tsune.v1.Job":               {"tsune.v1.Job"},
		"tsune.v1.JobState":          {"tsune.v1.JobState"},
	} {
		if got := api.Only(name).names(); !slices.Equal(got, want) {
			t.Errorf("%s gives %v, want %v", name, got, want)
		}
	}
}
