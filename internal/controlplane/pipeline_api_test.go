package controlplane_test

import (
	"testing"

	runnerv1 "github.com/LeonBerner/tsune/api/runner/v1"
	tsunev1 "github.com/LeonBerner/tsune/api/tsune/v1"
	"github.com/LeonBerner/tsune/internal/config"
	"github.com/LeonBerner/tsune/internal/controlplane/planetest"
	"github.com/LeonBerner/tsune/internal/factory"
)

func TestSettingsReportThePipelineGitHubIssuesAndLinearUse(t *testing.T) {
	work := []runnerv1.Step{{Name: "work", Run: "true"}}
	options := planetest.Options{Factory: planetest.Pipelines(
		factory.Pipeline{Name: "fast", Steps: work}, factory.Pipeline{Name: "issues-pipe", Steps: work}, factory.Pipeline{Name: "linear-pipe", Steps: work},
	), Config: startsWith("fast")}
	p := planetest.Start(t, options)
	options.Config = func(settings *config.Config) {
		settings.Server.DefaultPipeline = "fast"
		settings.GitHubIssues = &config.GitHubIssues{Pipeline: "issues-pipe", Token: "ghp_test"}
		settings.Linear = config.Linear{AppUserID: "app-1", AllowedUsers: []string{"u1"}, Pipeline: "linear-pipe", Teams: map[string]string{"ENG": "owner/repo"}, Token: "lin_test"}
	}
	p = p.Beside(t, options)
	if issues := githubSettings(t, p, false).Issues; issues.Pipeline != "issues-pipe" {
		t.Fatalf("github issues settings = %v", issues)
	}
	if linear := planetest.Must(t, p.Operator.Setup.GetLinearSettings, &tsunev1.GetLinearSettingsRequest{}); linear.Pipeline != "linear-pipe" {
		t.Fatalf("linear settings = %v", linear)
	}
}
