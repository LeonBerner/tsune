package config

import (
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
		GitHub: GitHub{App: &GitHubApp{PrivateKeyFile: "/secret/app.pem", PrivateKeyCommand: []string{"cat", "/secret/command.pem"}}},
	}
	var got []string
	for _, place := range tsuneConfig.FactoryFolder().Places {
		if place.Private {
			got = append(got, place.Path)
		}
	}
	for _, want := range []string{tsuneConfig.path, "/home/me/.tsune/state", "/secret/jobs.db", "/secret/jobs.db-wal", "/secret/tls.key", "/secret/app.pem", "/secret/command.pem"} {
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

func TestAReloadThatKeepsADatabaseJudgesTheOneThatIsInUse(t *testing.T) {
	inUse := Config{path: "/home/me/.tsune/config.yaml", Server: Server{Factory: "/home/me/.tsune", Database: "/data/jobs.db"}}
	next := inUse
	next.Server.Database = "/home/me/.tsune/skills/jobs.db"
	if err := next.FactoryFolder().CheckPlaces(); err == nil {
		t.Error("a database in skills/ is accepted")
	}
	next.Server.Database = inUse.Server.Database
	if err := next.FactoryFolder().CheckPlaces(); err != nil {
		t.Errorf("the database that stays is refused: %v", err)
	}
	if err := next.WithPlaces(factory.Place{Setting: "token_file", Path: "/home/me/.tsune/scripts/token", Private: true}).FactoryFolder().CheckPlaces(); err == nil {
		t.Error("a token in scripts/ is accepted")
	}
}
