package config

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/LeonBerner/tsune/internal/factory"
)

func textsIn(kind reflect.Type, name string) []string {
	switch kind.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Map:
		return textsIn(kind.Elem(), name)
	case reflect.Struct:
		var found []string
		for field := range kind.Fields() {
			key, _, _ := strings.Cut(field.Tag.Get("yaml"), ",")
			if key != "" && key != "-" {
				found = append(found, textsIn(field.Type, strings.TrimPrefix(name+"."+key, "."))...)
			}
		}
		return found
	case reflect.String:
		return []string{name}
	}
	return nil
}

func TestEachSettingOfTheServerIsPrivateOrHoldsNoSecretFile(t *testing.T) {
	tsuneConfig := Config{
		path:   "/home/me/.tsune/config.yaml",
		Server: Server{Factory: "/home/me/.tsune", configDir: "/home/me/.tsune", Database: "/secret/jobs.db", TLSCert: "/tls.crt", TLSKey: "/secret/tls.key"},
		GitHub: GitHub{App: &GitHubApp{PrivateKeyFile: "/secret/app.pem", PrivateKeyCommand: []string{"cat", "/secret/command.pem", "--file=/secret/word.pem", "--url=https://example.test"}}},
	}
	var got []string
	for _, place := range tsuneConfig.FactoryFolder().Places {
		if place.Private {
			got = append(got, place.Path)
		}
	}
	for _, want := range []string{tsuneConfig.path, "/home/me/.tsune/state", "/secret/jobs.db", "/secret/jobs.db-wal", "/secret/tls.key", "/secret/app.pem", "/secret/command.pem", "/secret/word.pem"} {
		if !slices.Contains(got, want) {
			t.Errorf("the private places are %q, without %s", got, want)
		}
	}
	if slices.Contains(got, "/tls.crt") {
		t.Errorf("the private places are %q, want no certificate", got)
	}

	private := []string{"server.database", "server.tls_key", "github.app.private_key_file", "github.app.private_key_command"}
	noSecretFile := []string{
		"server.listen", "server.public_url", "server.trusted_proxies", "server.factory", "server.default_pipeline", "server.run_timeout", "server.queue_timeout", "server.tls_cert",
		"auth.bootstrap_admin", "auth.proxy.header", "auth.proxy.match",
		"github.handle", "github.repositories", "github.review_bots",
		"github_issues.label", "github_issues.in_progress_label", "github_issues.allowed_apps", "github_issues.repositories", "github_issues.pipeline",
		"linear.app_user_id", "linear.allowed_users", "linear.pipeline", "linear.projects", "linear.teams", "linear.poll_interval",
		"notify.webhook", "telemetry.otlp_endpoint", "telemetry.metrics_listen",
		"forges.host", "forges.kind", "forges.handle", "forges.repositories", "forges.api_url", "forges.token_env", "forges.review_bots",
		"forges.issues.label", "forges.issues.in_progress_label", "forges.issues.repositories", "forges.issues.pipeline",
		"projects.home",
	}
	for _, name := range textsIn(reflect.TypeFor[Config](), "") {
		if !slices.Contains(private, name) && !slices.Contains(noSecretFile, name) {
			t.Errorf("decide if %s can name a file with a secret: add it to ownPathSettings, which the sandbox, the loader of the factory and a reload read, and to this test, or only to noSecretFile", name)
		}
	}
}

func TestAReloadJudgesTheDatabaseThatRunsAndTheOneThatIsWritten(t *testing.T) {
	folder := t.TempDir()
	path := filepath.Join(folder, "config.yaml")
	write := func(database string) {
		t.Helper()
		if err := os.WriteFile(path, []byte("server:\n  database: "+database+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("data/jobs.db")
	running, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	for database, refused := range map[string]bool{"data/other.db": false, "skills/jobs.db": true} {
		write(database)
		next, err := running.LoadAgain()
		if err != nil {
			t.Fatal(err)
		}
		next.Server.Database = running.Server.Database
		if err := next.FactoryFolder().CheckPlaces(); (err != nil) != refused {
			t.Errorf("with %s written and the old database kept, the check says %v, want a refusal: %t", database, err, refused)
		}
	}

	write("other/jobs.db\n  factory: data")
	next, err := running.LoadAgain()
	if err != nil {
		t.Fatal(err)
	}
	if err := next.FactoryFolder().CheckPlaces(); err == nil {
		t.Error("a factory folder with the database that runs is accepted")
	}
	if err := running.WithPlaces(factory.Place{Setting: "token_file", Path: filepath.Join(folder, "scripts", "token"), Private: true}).FactoryFolder().CheckPlaces(); err == nil {
		t.Error("a token in scripts/ is accepted")
	}

	write("data/third.db")
	later, err := next.LoadAgain()
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(later.FactoryFolder().Places, func(place factory.Place) bool { return place.Path == filepath.Join(folder, "data", "jobs.db") }) {
		t.Error("a database that no settings name any more still counts")
	}
}
