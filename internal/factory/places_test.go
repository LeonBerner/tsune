package factory

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAPathInAFactoryFolderIsRefusedByEachNameOfTheFolder(t *testing.T) {
	const composed, decomposed = "\u00fcber", "u\u0308ber"
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	shared := func(name string) Folder { return Folder{Path: filepath.Join(root, name), Shared: true} }
	for _, folder := range []string{"there/skills", composed + "-there"} {
		if err := os.MkdirAll(filepath.Join(root, folder), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(root, "there"), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(os.Mkdir(filepath.Join(root, "named"), 0o700), os.Symlink(filepath.Join(root, "there", "skills"), filepath.Join(root, "named", "scripts"))); err != nil {
		t.Fatal(err)
	}
	// SKILLS is the folder skills on a Mac, and another folder on Linux.
	oneFolder := func(name, other string) bool {
		first, err := os.Stat(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		second, err := os.Stat(filepath.Join(root, other))
		return err == nil && os.SameFile(first, second)
	}
	for name, test := range map[string]struct {
		folder Folder
		path   string
		in     bool
	}{
		"the name":                               {shared("there"), "there/skills/run", true},
		"the folder itself":                      {shared("there"), "there/skills", true},
		"another case":                           {shared("there"), "there/SKILLS/run", oneFolder("there/skills", "there/SKILLS")},
		"a long s":                               {shared("there"), "there/\u017fkills/run", oneFolder("there/skills", "there/\u017fkills")},
		"a long s in a folder that is not there": {shared("there"), "there/\u017fcripts/run", true},
		"a link above":                           {shared("link"), "there/scripts/run", true},
		"another form of an umlaut":              {Folder{Path: filepath.Join(root, composed)}, decomposed + "/key", true},
		"another form, and the folder is there":  {Folder{Path: filepath.Join(root, composed+"-there")}, decomposed + "-there/key", oneFolder(composed+"-there", decomposed+"-there")},
		"a linked folder in a named one":         {Folder{Path: filepath.Join(root, "named")}, "there/skills/run", true},
		"a name that only starts the same":       {shared("there"), "there/skills-of-mine/run", false},
		"a file beside":                          {shared("there"), "there/state/run", false},
		"the folder above":                       {shared("there"), "there", false},
	} {
		t.Run(name, func(t *testing.T) {
			path := test.path
			if !filepath.IsAbs(path) {
				path = filepath.Join(root, path)
			}
			test.folder.Places = []Place{{Setting: "data_directory", Path: path, Private: true}}
			if err := test.folder.CheckPlaces(); (err != nil) != test.in || err != nil && !strings.Contains(err.Error(), "data_directory") {
				t.Errorf("err = %v, want a refusal: %t", err, test.in)
			}
		})
	}
}

func TestAPageDoesNotSayWhereANamedFactoryFolderIs(t *testing.T) {
	root := t.TempDir()
	folder := Folder{Path: filepath.Join(root, "ours"), NamedBy: "server.factory", Places: []Place{{Setting: "server.tls_key", Path: filepath.Join(root, "ours", "tls.key"), Private: true}}}
	want := "server.tls_key is in the factory folder, which holds factory files, so a run could get it or change it"
	if got := PageText(folder.CheckPlaces(), folder.Path); got != want {
		t.Errorf("the page says %q, want %q", got, want)
	}
}
