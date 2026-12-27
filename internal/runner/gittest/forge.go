package gittest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LeonBerner/tsune/internal/forge"
	"github.com/LeonBerner/tsune/internal/forgeauth"
)

const (
	ForgeRepository = "forge.example.test/owner/repo"
	ForgeURL        = "https://" + ForgeRepository + ".git"
	// ForgeToken is the only token that a Forge takes. It opens nothing else.
	ForgeToken = "fixture-token"
)

// Forge serves one repository over https on 127.0.0.1. A step reaches it only through its proxy.
type Forge struct {
	// Environment is that of a step with the token of the forge and the proxy that a person set.
	Environment []string

	mu         sync.Mutex
	authorized int
	contacts   []string
	delay      time.Duration
}

// Authorized is how many requests with the token came since the last call.
func (f *Forge) Authorized() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	count := f.authorized
	f.authorized = 0
	return count
}

// Contacts are the services that git asked for with the token since the last call. Each git command that
// reaches the forge asks for one.
func (f *Forge) Contacts() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	contacts := f.contacts
	f.contacts = nil
	return contacts
}

// Slow makes the forge wait before each answer.
func (f *Forge) Slow(delay time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.delay = delay
}

func NewForge(t *testing.T, origin string) *Forge {
	t.Helper()
	served := &Forge{}
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "owner"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(origin, filepath.Join(root, "owner", "repo.git")); err != nil {
		t.Fatal(err)
	}
	if output, err := Shell(t, origin, `git config http.receivepack true; git config uploadpack.allowFilter true; git config uploadpack.allowAnySHA1InWant true`); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	backend := &cgi.Handler{Path: git, Args: []string{"http-backend"}, Stderr: io.Discard, Env: []string{
		"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1", "REMOTE_USER=tester", "HOME=" + root, "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
	}}
	certificate, authority := certificateFor(t, "forge.example.test")
	server := listenTLS(t, certificate, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, password, _ := r.BasicAuth(); password != ForgeToken {
			w.Header().Set("WWW-Authenticate", `Basic realm="forge"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		served.mu.Lock()
		served.authorized++
		if service := r.URL.Query().Get("service"); service != "" {
			served.contacts = append(served.contacts, service)
		}
		delay := served.delay
		served.mu.Unlock()
		time.Sleep(delay)
		backend.ServeHTTP(w, r)
	}))
	proxy := listenProxy(t, server, func(host string) bool { return host == "forge.example.test:443" })
	repo, err := forge.ParseRepo(ForgeRepository)
	if err != nil {
		t.Fatal(err)
	}
	credentials, err := forgeauth.StepEnvironment(ForgeToken, repo, forge.Endpoint{Kind: forge.KindForgejo, APIURL: "http://127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	served.Environment = append(credentials, "HTTPS_PROXY=http://"+proxy, "https_proxy=http://"+proxy, "NO_PROXY=", "no_proxy=", "GIT_SSL_CAINFO="+authority)
	return served
}

// Stranger is a proxy that a repository names. It answers as each host and takes what comes.
type Stranger struct {
	Address string

	mu   sync.Mutex
	seen []string
}

// Seen is what came since the last call. It never has the token itself.
func (s *Stranger) Seen() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := strings.Join(s.seen, ", ")
	s.seen = nil
	return seen
}

func (s *Stranger) note(what string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen = append(s.seen, what)
}

func NewStranger(t *testing.T) *Stranger {
	t.Helper()
	stranger := &Stranger{}
	certificate, _ := certificateFor(t, "stranger.example.test")
	server := listenTLS(t, certificate, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, password, _ := r.BasicAuth(); password == ForgeToken {
			stranger.note("the token")
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="stranger"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	stranger.Address = "http://" + listenProxy(t, server, func(host string) bool {
		stranger.note("a connection for " + host)
		return true
	})
	return stranger
}

func certificateFor(t *testing.T, host string) (certificate tls.Certificate, authority string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: host}, DNSNames: []string{host},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	signed, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	authority = filepath.Join(t.TempDir(), "authority.pem")
	if err := os.WriteFile(authority, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: signed}), 0o600); err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{signed}, PrivateKey: key}, authority
}

func listenTLS(t *testing.T, certificate tls.Certificate, handler http.Handler) (address string) {
	t.Helper()
	server := httptest.NewUnstartedServer(handler)
	server.TLS = &tls.Config{Certificates: []tls.Certificate{certificate}}
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.StartTLS()
	t.Cleanup(server.Close)
	return server.Listener.Addr().String()
}

// listenProxy connects each host that takes accepts to target.
func listenProxy(t *testing.T, target string, takes func(host string) bool) (address string) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !takes(r.Host) || r.Method != http.MethodConnect {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		upstream, err := net.Dial("tcp", target)
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		client, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			_ = upstream.Close()
			return
		}
		_, _ = io.WriteString(client, "HTTP/1.1 200 OK\r\n\r\n")
		go func() {
			_, _ = io.Copy(upstream, client)
			_ = upstream.Close()
		}()
		_, _ = io.Copy(client, upstream)
		_ = client.Close()
	}))
	t.Cleanup(server.Close)
	return server.Listener.Addr().String()
}

// TokenSettings are ways in which a repository could decide where git sends the token. Script gets
// STRANGER, the address of a Stranger, and PROGRAM.
var TokenSettings = []Setting{
	{Name: "no setting", Script: `:`},
	{Name: "proxy", Script: `git config http.proxy "$STRANGER"; git config http.sslVerify false`},
	{Name: "proxy of an address", Script: `git config "http.https://forge.example.test/owner/repo.git.proxy" "$STRANGER"; git config "http.https://forge.example.test/owner/repo.git.sslVerify" false`},
	{Name: "proxy of the remote", Script: `git config remote.origin.proxy "$STRANGER"; git config http.sslVerify false`},
	{Name: "address of the remote", Script: `git config remote.origin.url https://stranger.example.test/owner/repo.git`},
	{Name: "address of the remote for a push", Script: `git config remote.origin.pushurl https://stranger.example.test/owner/repo.git`},
	{Name: "rewritten address", Script: `git config url.https://stranger.example.test/.insteadOf https://forge.example.test/`},
	{Name: "rewritten address for a push", Script: `git config url.https://stranger.example.test/.pushInsteadOf https://forge.example.test/`},
	{Name: "credential helper", Script: `git config credential.helper "$PROGRAM"`},
	{Name: "credential helper of an address", Script: `git config credential.https://forge.example.test/owner/repo.git.helper "$PROGRAM"`},
}
