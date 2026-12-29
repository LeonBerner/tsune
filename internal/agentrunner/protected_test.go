//go:build darwin || linux

package agentrunner

import (
	"io"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/kuberunner"
	"github.com/LeonBerner/tsune/internal/runner"
)

func TestLoginCopyTakesNoProtectedPath(t *testing.T) {
	p := newProtectedHome(t)
	p.write(t, ".config/tool/settings", "")
	for copied, want := range map[string]string{
		".tsune/state": p.path(".tsune"), ".config": p.path(".config/secret"), ".config/tool": "",
	} {
		settings := p.settings(Sandbox{Deny: []string{p.path(".config/secret")}})
		settings.Login = Login{Enabled: true, Copy: []string{copied}}
		local, err := NewLocal(settings, io.Discard)
		if err == nil {
			local.Close()
		}
		if want == "" && err != nil || want != "" && (err == nil || !strings.HasPrefix(err.Error(), "login.copy: ") || !strings.Contains(err.Error(), want)) {
			t.Errorf("login.copy: [%s] gives %v", copied, err)
		}
	}
}

func textsIn(kind reflect.Type, name string) []string {
	switch kind.Kind() {
	case reflect.Pointer, reflect.Slice:
		return textsIn(kind.Elem(), name)
	case reflect.Struct:
		var found []string
		for field := range kind.Fields() {
			found = append(found, textsIn(field.Type, strings.TrimPrefix(name+"."+field.Name, "."))...)
		}
		return found
	case reflect.Bool, reflect.Int, reflect.Int64, reflect.Float64:
		return nil
	}
	return []string{name}
}

func TestEachSettingOfALocalRunnerIsProtectedOrHoldsNoSecretFile(t *testing.T) {
	const secret = "/secret"
	settings := Settings{
		TokenFile: secret + "/token", DataDirectory: secret + "/data",
		Credentials: []runner.Credential{{File: secret + "/key"}}, Sandbox: Sandbox{Deny: []string{secret + "/denied"}},
		Kubernetes: &kuberunner.Settings{Kubeconfig: secret + "/kube"},
	}
	want := []string{"/home/me/.tsune", secret + "/token", secret + "/data", secret + "/key", secret + "/kube", secret + "/denied"}
	if got := settings.protectedPaths(filepath.FromSlash("/home/me")); !slices.Equal(got, want) {
		t.Errorf("protected = %q, want %q", got, want)
	}
	protected := []string{"TokenFile", "DataDirectory", "Credentials.File", "Kubernetes.Kubeconfig", "Sandbox.Deny"}
	noSecretFile := []string{"Env", "Credentials.Name", "Credentials.Hosts", "Labels", "ACP", "Sandbox.Read", "Sandbox.Write", "Sandbox.Unwritable", "Sandbox.Reach", "Login.Copy", "StepUsers", "ControlPlane", "server.URL", "server.Addresses", "server.Token", "server.GitHubToken", "whole",
		"Kubernetes.Context", "Kubernetes.Namespace", "Kubernetes.Image", "Kubernetes.Secret", "Kubernetes.ProxyURL", "Kubernetes.AllowedHosts", "Kubernetes.VolumeSize",
		"Docker.Image", "Docker.Runtime", "Docker.Network", "Docker.AllowedHosts", "Docker.Memory", "Docker.Env", "Docker.Harnesses"}
	for _, name := range textsIn(reflect.TypeFor[Settings](), "") {
		if !slices.Contains(protected, name) && !slices.Contains(noSecretFile, name) {
			t.Errorf("decide if %s can name a file that no step may read: add it to PrivatePaths, which the sandbox and the loader of the factory read, and to this test, or only to noSecretFile", name)
		}
	}
}
