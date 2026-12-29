package jobs_test

import (
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	eventsv1 "github.com/LeonBerner/tsune/api/events/v1"
)

var bodies = []eventsv1.Body{
	eventsv1.Created{}, eventsv1.Started{}, eventsv1.Ended{}, eventsv1.CannotRun{}, eventsv1.Unclaimed{}, eventsv1.Input{},
	eventsv1.Approved{}, eventsv1.Denied{}, eventsv1.SentBack{}, eventsv1.TimedOut{}, eventsv1.Cancelled{}, eventsv1.RunAgain{},
	eventsv1.PullRequest{}, eventsv1.Checks{}, eventsv1.Requeued{}, eventsv1.Commented{}, eventsv1.FilesRead{}, eventsv1.FilesUnanswered{},
}

func TestTheEventsPageHasEachTypeAndEachField(t *testing.T) {
	page := readFile(t, "../../docs/job-events.md")
	_, types, _ := strings.Cut(page, "\n## Types\n")
	types, meanings, _ := strings.Cut(types, "\n## Fields of the body\n")
	inPage := map[string][]string{}
	for _, row := range regexp.MustCompile("(?m)^\\| `([a-z_.]+)` \\|.*\\|(.*)\\|$").FindAllStringSubmatch(types, -1) {
		inPage[row[1]] = namesIn(row[2])
	}
	var explained []string
	for _, row := range regexp.MustCompile("(?m)^\\| (`[^|]+) \\|").FindAllStringSubmatch(meanings, -1) {
		explained = append(explained, namesIn(row[1])...)
	}

	inCode, all := map[string][]string{}, map[string]bool{}
	for _, body := range bodies {
		for _, field := range fieldsOf(reflect.TypeOf(body), "") {
			all[field] = true
			if field != "from" && field != "to" && !strings.Contains(field, ".") {
				inCode[string(body.Type())] = append(inCode[string(body.Type())], field)
			}
		}
	}
	for _, constant := range regexp.MustCompile(`Type = "([a-z_.]+)"`).FindAllStringSubmatch(readFile(t, "../../api/events/v1/events.go"), -1) {
		name := constant[1]
		if fields, found := inPage[name]; !found || !slices.Equal(fields, inCode[name]) {
			t.Errorf("the page gives %s the fields %v, want %v", name, fields, inCode[name])
		}
		delete(inPage, name)
	}
	if len(inPage) != 0 {
		t.Errorf("the page has types that do not exist: %v", inPage)
	}
	for _, field := range explained {
		if !all[field] {
			t.Errorf("the page explains %s, which no event has, or explains it twice", field)
		}
		delete(all, field)
	}
	if len(all) != 0 {
		t.Errorf("the page does not explain %v", all)
	}
}

func namesIn(cell string) (names []string) {
	for _, name := range regexp.MustCompile("`([a-z_.]+)`").FindAllStringSubmatch(cell, -1) {
		names = append(names, name[1])
	}
	return names
}

func fieldsOf(body reflect.Type, prefix string) (fields []string) {
	for field := range body.Fields() {
		if field.Anonymous {
			fields = append(fields, fieldsOf(field.Type, prefix)...)
			continue
		}
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		fields = append(fields, prefix+name)
		kind := field.Type
		if kind.Kind() == reflect.Pointer {
			kind = kind.Elem()
		}
		if kind.Kind() == reflect.Struct && kind != reflect.TypeFor[time.Time]() {
			fields = append(fields, fieldsOf(kind, prefix+name+".")...)
		}
	}
	return fields
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}
