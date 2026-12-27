package cli

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/LeonBerner/tsune/api/tsune/v1/tsunev1connect"
	"github.com/LeonBerner/tsune/internal/jobwords"
)

func TestTheReadAfterAnAnswerEndsSoon(t *testing.T) {
	limit := timeToReadAgain
	timeToReadAgain = 100 * time.Millisecond
	t.Cleanup(func() { timeToReadAgain = limit })
	hangs := make(chan struct{})
	url := httptestServer(t, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-hangs:
		}
	}))
	t.Cleanup(func() { close(hangs) })
	jobs := newClient(controlPlane{url: url}, 20*time.Second, tsunev1connect.NewJobServiceClient)
	started := time.Now()
	if page := pageNow(t.Context(), jobs, jobID); page != nil || time.Since(started) > 10*time.Second {
		t.Errorf("after %s the page is %v, want none after the short limit", time.Since(started), page)
	}
}

func TestThePortHidesTheTokenThatItAsksWith(t *testing.T) {
	plane := decisionsOf(atAGateToDecide())
	plane.unread = connect.NewError(connect.CodeInternal, errors.New("no "+secretToken))
	p := portAt(t, plane, clientRevision.Revision)
	p.Server.(*serverOfPerson).token.Store("an older token")
	_, none := p.Ask(t.Context(), jobID, jobwords.Approval)
	requireSafe(t, none.Reason)
}
