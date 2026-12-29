package examples_test

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/LeonBerner/tsune/internal/factory"
)

func TestTheTemplateAndTheRecipesNameTheirWorkPart(t *testing.T) {
	guide := readDoc(t, "recipes.md")
	folders := map[string]string{"default": filepath.Join(repoRoot(t), "templates", "playbooks")}
	for _, recipe := range recipes {
		folders[recipe.pipeline] = installInAnEmptyFolder(t, blockAfter(t, guide, recipe.heading, "sh"))
	}
	for name, folder := range folders {
		loaded, err := factory.Load(folder)
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"implement"}
		if name == "plan-across-repos" {
			want = []string{"plan"}
		}
		if pipeline, ok := loaded.Pipeline(name); !ok || !slices.Equal(pipeline.Work, want) {
			t.Errorf("the work part of %s is %q, want %q", name, pipeline.Work, want)
		}
	}
}
