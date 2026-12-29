package config

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/LeonBerner/tsune/internal/database/dsn"
	"github.com/LeonBerner/tsune/internal/factory"
	"github.com/LeonBerner/tsune/internal/strictyaml"
)

// OwnPaths are the paths of the server that no step may change. No step may read Private either.
type OwnPaths struct{ Private, Unwritable []string }

const factorySetting = "server.factory"

// ownPathSettings has each setting that names a path of the server. The runner of tsune start closes them
// once, at its start, and KeepOwnPaths holds a reload to what it closed. No path here can be in the factory,
// because each run gets the files of the factory.
var ownPathSettings = []struct {
	name  string
	paths func(Config) OwnPaths
	keep  func(next *Config, running Config)
}{
	{
		"server.database",
		func(c Config) OwnPaths { return OwnPaths{Private: dsn.Files(c.Server.Database)} },
		func(next *Config, running Config) { next.Server.Database = running.Server.Database },
	},
	{
		"server.tls_key",
		func(c Config) OwnPaths { return OwnPaths{Private: named(c.Server.TLSKey)} },
		func(next *Config, running Config) {
			next.Server.TLSCert, next.Server.TLSKey = running.Server.TLSCert, running.Server.TLSKey
		},
	},
	{
		"github.app",
		func(c Config) OwnPaths {
			if c.GitHub.App == nil {
				return OwnPaths{}
			}
			return OwnPaths{Private: named(c.GitHub.App.PrivateKeyFile), Unwritable: absolute(c.GitHub.App.PrivateKeyCommand)}
		},
		func(next *Config, running Config) {
			next.GitHub.App, next.GitHub.Handle, next.GitHub.handleFrom = running.GitHub.App, running.GitHub.Handle, running.GitHub.handleFrom
		},
	},
	{
		factorySetting,
		func(c Config) OwnPaths {
			if c.Server.Factory == "" {
				return OwnPaths{}
			}
			return OwnPaths{Unwritable: c.Server.factoryFolder().Paths()}
		},
		func(next *Config, running Config) {
			next.Server.Factory, next.Server.factoryNamed = running.Server.Factory, running.Server.factoryNamed
		},
	},
}

func named(path string) []string {
	if path == "" {
		return nil
	}
	return []string{path}
}

func absolute(words []string) []string {
	return slices.DeleteFunc(slices.Clone(words), func(word string) bool { return !filepath.IsAbs(word) })
}

// valuesIn finds the path in a word such as --file=/a/key.
func valuesIn(words []string) []string {
	var values []string
	for _, word := range words {
		_, value, _ := strings.Cut(word, "=")
		values = append(values, value)
	}
	return values
}

func (c Config) ownPlaces() []factory.Place {
	const settingsFile = "the settings file"
	places := []factory.Place{
		{Setting: settingsFile, Path: c.path, Private: true},
		{Setting: "the state of " + settingsFile, Path: filepath.Join(c.Server.configDir, StateDir), Private: true},
		{Setting: "server.tls_cert", Path: c.Server.TLSCert},
	}
	if app := c.GitHub.App; app != nil {
		// Only the factory is closed to these, because a word such as HOME=/home/me names no file of the server.
		for _, path := range absolute(valuesIn(app.PrivateKeyCommand)) {
			places = append(places, factory.Place{Setting: "github.app", Path: path, Private: true})
		}
	}
	for _, setting := range ownPathSettings {
		if setting.name == factorySetting {
			continue
		}
		paths := setting.paths(c)
		for _, path := range slices.Concat(paths.Private, paths.Unwritable) {
			places = append(places, factory.Place{Setting: setting.name, Path: path, Private: true})
		}
	}
	return places
}

func (c Config) OwnPaths() OwnPaths {
	all := OwnPaths{Private: []string{c.path}}
	for _, setting := range ownPathSettings {
		paths := setting.paths(c)
		all.Private = append(all.Private, paths.Private...)
		all.Unwritable = append(all.Unwritable, paths.Unwritable...)
	}
	for _, path := range all.Unwritable {
		all.Unwritable = append(all.Unwritable, strictyaml.Followed(path))
	}
	return all
}

// KeepOwnPaths puts the running value back into each setting with a path that is not in closed, and names
// what it put back. It fails if a link now leads to a path that is not in closed.
func (c *Config) KeepOwnPaths(running Config, closed OwnPaths) ([]string, error) {
	var kept []string
	handle := c.GitHub.Handle
	for _, setting := range ownPathSettings {
		if paths := setting.paths(*c); !holdsAll(closed.Private, paths.Private) || !holdsAll(closed.Unwritable, paths.Unwritable) {
			setting.keep(c, running)
			kept = append(kept, setting.name)
		}
	}
	if c.GitHub.Handle != handle {
		kept = append(kept, "github.handle")
	}
	for _, setting := range ownPathSettings {
		for _, path := range setting.paths(*c).Unwritable {
			if target := strictyaml.Followed(path); !slices.Contains(closed.Unwritable, target) {
				return kept, fmt.Errorf("%s: %s now leads to %s, and a step can possibly write there; restart Tsune to use it", setting.name, path, target)
			}
		}
	}
	return kept, checkOwnReviewBots(c.GitHub)
}

func holdsAll(paths, wanted []string) bool {
	return !slices.ContainsFunc(wanted, func(path string) bool { return !slices.Contains(paths, path) })
}
