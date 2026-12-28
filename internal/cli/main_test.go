package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LeonBerner/tsune/internal/config"
	"github.com/LeonBerner/tsune/internal/fakegh"
	"github.com/LeonBerner/tsune/internal/porttest"
	"github.com/LeonBerner/tsune/internal/runner/gittest"
	"github.com/LeonBerner/tsune/internal/sandbox"
	"github.com/LeonBerner/tsune/internal/splittest"
)

const (
	asTsuneEnv  = "TSUNE_TEST_AS_TSUNE"
	defaultPort = porttest.DefaultPort

	refusedEnv = "TSUNE_TEST_REFUSED"
)

var errDefaultPort = porttest.ErrDefaultPort

func TestMain(m *testing.M) {
	sandbox.BecomeStep(os.Args)
	if os.Getenv(asTsuneEnv) != "" {
		porttest.RefuseIn(os.Getenv(refusedEnv))
		os.Exit(Execute(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr, "test"))
	}
	if store := os.Getenv(asLFSEnv); store != "" {
		if err := lfs(store, os.Args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	porttest.Refuse()
	offline, err := gittest.Offline()
	if err != nil {
		panic(err)
	}
	home, err := os.MkdirTemp("", "tsune-cli-home-")
	if err != nil {
		panic(err)
	}
	for name, value := range map[string]string{"HOME": home, refusedEnv: filepath.Join(home, "refused"), config.ListenEnv: "127.0.0.1:0"} {
		if err := os.Setenv(name, value); err != nil {
			panic(err)
		}
	}
	madeFolders = filepath.Join(home, "made")
	works := commandTransport
	commandTransport = func() http.RoundTripper {
		if used := transportOfTest.Load(); used != nil {
			return *used
		}
		return works()
	}
	if err := fakegh.Refuse(offline, os.Getenv(refusedEnv)); err != nil {
		panic(err)
	}
	code := porttest.Code(splittest.Main(m), os.Getenv(refusedEnv))
	_ = os.RemoveAll(home)
	_ = os.RemoveAll(offline)
	os.Exit(code)
}

// A program can still ask for its transport when the next test starts.
var transportOfTest atomic.Pointer[http.RoundTripper]

func replaceTransport(transport http.RoundTripper) (putBack func()) {
	before := transportOfTest.Swap(&transport)
	return func() { transportOfTest.Store(before) }
}

func TestNoTestReachesTheServerOrTheFolderOfAPerson(t *testing.T) {
	porttest.ExpectRefusals(t)
	configPath := writeConfigFile(t, t.TempDir(), "config.yaml", "server:\n  listen: 127.0.0.1:"+defaultPort+"\n")
	settings, err := loadConfig(&commandOptions{configPath: configPath})
	if err != nil || settings.Server.Listen != "127.0.0.1:0" {
		t.Errorf("a start in a test listens on %s, err = %v", settings.Server.Listen, err)
	}
	for name, client := range map[string]*http.Client{
		"the default client": http.DefaultClient,
		"a clone":            {Transport: http.DefaultTransport.(*http.Transport).Clone()},
		"a command":          {Transport: commandTransport()},
	} {
		if response, err := client.Get("http://127.0.0.1:" + defaultPort); !errors.Is(err, errDefaultPort) {
			t.Errorf("%s: response = %v, err = %v; want a refusal before the request", name, response, err)
		}
	}
	if home, err := os.UserHomeDir(); err != nil || !strings.HasPrefix(filepath.Base(home), "tsune-cli-home-") {
		t.Errorf("the home of a test is %s, err = %v", home, err)
	}
}
