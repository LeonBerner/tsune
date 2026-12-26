package cli

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/tui"
)

type panicsAt string

func (p panicsAt) RoundTrip(request *http.Request) (*http.Response, error) {
	if strings.HasSuffix(request.URL.Path, string(p)) {
		panic(errors.New(panicText))
	}
	return nil, errors.New("this server is away")
}

func TestAPanicOfTheCheckOfTheRevisionReachesTheCaller(t *testing.T) {
	ownTerminal(t)
	useTransport(t, panicsAt("/GetServer"))
	server := &serverOfPerson{options: &commandOptions{}, flags: serverFlags{url: planeURL, token: secretToken}}
	var caught any
	func() {
		defer func() { caught = recover() }()
		server.Follow(t.Context(), func(tui.Inbox) {})
	}()
	if report := fmt.Sprint(caught); !strings.Contains(report, panicText) || !strings.Contains(report, "checkRevision") {
		t.Errorf("the caller gets %v, want the panic and the place of it", caught)
	}
}
