package examples_test

import (
	"regexp"
	"testing"

	"github.com/LeonBerner/tsune/examples"
	"github.com/LeonBerner/tsune/internal/config"
	"github.com/LeonBerner/tsune/internal/strictyaml"
)

func TestEachSettingInACommentOfTheExampleConfigExists(t *testing.T) {
	body, err := examples.Files.ReadFile("config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	setting := regexp.MustCompile(`(?m)^( *)# ?( *)(?:# )?([\w/]+:(?: .*)?)$`)
	if found := len(setting.FindAll(body, -1)); found < 20 {
		t.Fatalf("found %d settings in comments, which means the pattern no longer matches them", found)
	}
	if err := strictyaml.Decode("config.yaml", setting.ReplaceAll(body, []byte("$1$2$3")), &config.Config{}); err != nil {
		t.Error(err)
	}
}
