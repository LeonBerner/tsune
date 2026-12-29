package examples_test

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/LeonBerner/tsune/internal/factory"
)

func TestTheTemplateAndTheRecipesOnDefaultLetARepositoryFillOnlyImplement(t *testing.T) {
	guide := readDoc(t, "recipes.md")
	folders := map[string]string{"default": filepath.Join(repoRoot(t), "templates", "playbooks")}
	for _, recipe := range recipes {
		if recipe.pipeline != "plan-across-repos" {
			folders[recipe.pipeline] = installInAnEmptyFolder(t, blockAfter(t, guide, recipe.heading, "sh"))
		}
	}
	for name, folder := range folders {
		loaded, err := factory.Load(folder)
		if err != nil {
			t.Fatal(err)
		}
		if pipeline, ok := loaded.Pipeline(name); !ok || !slices.Equal(pipeline.Work, []string{"implement"}) {
			t.Errorf("the work part of %s is %q, want only implement", name, pipeline.Work)
		}
	}
}
