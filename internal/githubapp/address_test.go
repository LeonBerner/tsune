package githubapp

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestTheLoginOfTheAppStaysAtTheAddressOfGitHub(t *testing.T) {
	for where, address := range map[string]func(string) string{
		"another port": func(address string) string { return address },
		"another host": func(address string) string { return strings.Replace(address, "127.0.0.1", "localhost", 1) },
	} {
		t.Run(where, func(t *testing.T) {
			var calls, logins atomic.Int32
			other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Header.Get("Authorization") != "" {
					logins.Add(1)
				}
				_, _ = w.Write([]byte(`{"id":42,"account":{"login":"owner"}}`))
			}))
			t.Cleanup(other.Close)
			github := httptest.NewServer(http.RedirectHandler(address(other.URL)+"/repositories/7/installation", http.StatusMovedPermanently))
			t.Cleanup(github.Close)
			app := New(1234, testKey(t)).WithBaseURL(github.URL, &http.Client{})
			if err := app.Installed(t.Context(), "owner/repo"); err == nil {
				t.Error("the answer of another address counted")
			}
			if calls.Load() != 0 {
				t.Errorf("the other address got %d calls, %d of them with the login of the App; want none", calls.Load(), logins.Load())
			}
		})
	}
}
