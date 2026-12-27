package controlplane_test

import (
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/controlplane/planetest"
)

func TestThePagesOfAJobsEventsAreTheLogThatWatchJobSends(t *testing.T) {
	p := planetest.Start(t, planetest.Options{})
	id := p.StartJob(t, planetest.NewJob("e-pages")).Id
	for range 4 {
		flip(t, p, id)
	}
	last := lastSeq(t, p, id)
	stream := watchJob(t, p, id, new(int64(0)))
	var read int64
	for more := true; more; {
		page := planetest.Must(t, p.Operator.Jobs.ListJobEvents, &tsunev1.ListJobEventsRequest{JobId: id, AfterSeq: read, Limit: 2})
		if len(page.Events) == 0 || len(page.Events) > 2 {
			t.Fatalf("the page after %d has %d events, want 1 or 2", read, len(page.Events))
		}
		for _, event := range page.Events {
			read++
			if sent := nextEvents(t, stream, read, read); !proto.Equal(event, sent) {
				t.Errorf("the event is %v, want %v as WatchJob sends it", event, sent)
			}
		}
		if more = page.HasMore; page.NextSeq != read || more != (read < last) {
			t.Fatalf("after event %d of %d, next_seq = %d and has_more = %v", read, last, page.NextSeq, more)
		}
	}
	if page := planetest.Must(t, p.Operator.Jobs.ListJobEvents, &tsunev1.ListJobEventsRequest{JobId: id, AfterSeq: last}); len(page.Events) != 0 || page.NextSeq != last || page.HasMore {
		t.Errorf("the page after the last event is %v, want it empty, with the same seq", page)
	}
}

func TestListJobEventsHasALimitAndRefusesWhatIsNotInTheLog(t *testing.T) {
	p := planetest.Start(t, planetest.Options{})
	id := p.StartJob(t, planetest.NewJob("e-limit")).Id
	for name, test := range map[string]struct {
		request *tsunev1.ListJobEventsRequest
		code    connect.Code
	}{
		"the highest limit":         {&tsunev1.ListJobEventsRequest{JobId: id, Limit: 200}, 0},
		"a higher limit":            {&tsunev1.ListJobEventsRequest{JobId: id, Limit: 201}, connect.CodeInvalidArgument},
		"a negative limit":          {&tsunev1.ListJobEventsRequest{JobId: id, Limit: -1}, connect.CodeInvalidArgument},
		"a seq after the last one":  {&tsunev1.ListJobEventsRequest{JobId: id, AfterSeq: 1000}, connect.CodeInvalidArgument},
		"a negative seq":            {&tsunev1.ListJobEventsRequest{JobId: id, AfterSeq: -1}, connect.CodeInvalidArgument},
		"a job that does not exist": {&tsunev1.ListJobEventsRequest{JobId: "j_missing"}, connect.CodeNotFound},
	} {
		if _, err := planetest.Call(t, p.Operator.Jobs.ListJobEvents, test.request); planetest.CodeOf(err) != test.code {
			t.Errorf("%s = %v, want %v", name, err, test.code)
		}
	}
}
