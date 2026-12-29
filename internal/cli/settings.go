package cli

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/LeonBerner/tsune/internal/agentrunner"
	"github.com/LeonBerner/tsune/internal/config"
	"github.com/LeonBerner/tsune/internal/factory"
	"github.com/LeonBerner/tsune/internal/platform/termtext"
	"github.com/LeonBerner/tsune/internal/runnerconfig"
	"github.com/LeonBerner/tsune/internal/strictyaml"
	"github.com/spf13/cobra"
)

const (
	configFile = "config.yaml"
	runnerFile = "runner.yaml"
)

var plainInShell = regexp.MustCompile(`^[\w@%+=:,./-]+$`)

func loadConfig(options *commandOptions) (config.Config, error) {
	path, err := settingsPath(options.configPath, configFile)
	if err != nil {
		return config.Config{}, err
	}
	load := config.LoadConfig
	if options.configPath == "" {
		load = config.LoadOptional
	}
	loaded, err := load(path)
	if err != nil {
		return config.Config{}, wrongUse(err)
	}
	return loaded.WithPlaces(placesBeside(loaded.Path())...), nil
}

// placesBeside knows no path of a runner.yaml that does not load, because a server that runs no steps starts
// beside it.
func placesBeside(configPath string) []factory.Place {
	folder := filepath.Dir(configPath)
	path := filepath.Join(folder, runnerFile)
	places := []factory.Place{settingsPlace(filepath.Join(folder, configFile)), settingsPlace(path)}
	settings, err := runnerconfig.LoadOptional(path)
	if err != nil {
		return places
	}
	return append(places, placesOfRunner(settings, path)...)
}

func settingsPlace(path string) factory.Place {
	return factory.Place{Setting: "the settings file", Path: path, Private: true}
}

func placesOfRunner(settings agentrunner.Settings, path string) []factory.Place {
	places := []factory.Place{settingsPlace(path)}
	for _, private := range settings.PrivatePaths() {
		places = append(places, factory.Place{Setting: private.Setting, Path: private.Path, Private: true})
	}
	for _, named := range slices.Concat(settings.Sandbox.Read, settings.Sandbox.Write, settings.Sandbox.Deny) {
		// The paths are still as written when the sandbox is off.
		if absolute, err := strictyaml.Path(named, filepath.Dir(path)); err == nil {
			places = append(places, factory.Place{Setting: "sandbox", Path: absolute})
		}
	}
	return places
}

// factoryFolder is the one of the server whose settings are in folder.
func factoryFolder(stderr io.Writer, folder string) factory.Folder {
	path := filepath.Join(folder, configFile)
	server, err := config.LoadOptional(path)
	if err != nil {
		fmt.Fprintf(stderr, "tsune: warning: %s does not load: %s. So the runner does not know server.factory, and keeps its secrets only out of the factory files in %s\n", termtext.OneLine(path), termtext.OneLine(err.Error()), termtext.OneLine(folder))
		return factory.Folder{Path: folder, Shared: true}
	}
	return server.FactoryFolder()
}

// checkRunnerPlaces also reads the factory of ~/.tsune, because the runner can have its settings in another folder.
func checkRunnerPlaces(stderr io.Writer, settings agentrunner.Settings, path string, beside factory.Folder) error {
	folders := []factory.Folder{beside}
	if usual, err := defaultFolder(); err == nil && usual != filepath.Dir(path) {
		folders = append(folders, factoryFolder(stderr, usual))
	}
	for _, folder := range folders {
		folder.Places = placesOfRunner(settings, path)
		if err := folder.CheckPlaces(); err != nil {
			return wrongUse(err)
		}
	}
	return nil
}

func loadRunnerConfig(options *commandOptions) (agentrunner.Settings, error) {
	path, err := settingsPath(options.configPath, runnerFile)
	if err != nil {
		return agentrunner.Settings{}, err
	}
	load := runnerconfig.Load
	if options.configPath == "" {
		load = runnerconfig.LoadOptional
	}
	settings, err := load(path)
	if err != nil {
		return agentrunner.Settings{}, err
	}
	return closeOwnPaths(options.stderr, settings, path, factoryFolder(options.stderr, filepath.Dir(path)))
}

// homeFactoryFolder is the name in docs/home-repository.md, closed also when config.yaml does not load.
const homeFactoryFolder = "factory"

// closeOwnPaths closes both settings files and the state folder beside path to each step. beside is the factory
// folder of the server there.
func closeOwnPaths(stderr io.Writer, settings agentrunner.Settings, path string, beside factory.Folder) (agentrunner.Settings, error) {
	folder := filepath.Dir(path)
	if err := checkRunnerPlaces(stderr, settings, path, beside); err != nil {
		return agentrunner.Settings{}, err
	}
	if settings.Sandbox.Enabled {
		warnAboutMissingDeny(stderr, settings.Sandbox.Deny)
	}
	settings.Sandbox.Deny = append(settings.Sandbox.Deny, path, filepath.Join(folder, configFile), filepath.Join(folder, config.StateDir))
	for _, name := range append(factory.TopNames(), homeFactoryFolder) {
		settings.Sandbox.Unwritable = append(settings.Sandbox.Unwritable, filepath.Join(folder, name))
	}
	settings.Sandbox.Unwritable = append(settings.Sandbox.Unwritable, beside.Paths()...)
	return settings, nil
}

func warnAboutMissingDeny(stderr io.Writer, paths []string) {
	for _, path := range paths {
		if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
			fmt.Fprintf(stderr, "tsune: warning: sandbox.deny: %s does not exist, so check its name. The runner closes this path if it appears later\n", termtext.OneLine(path))
		}
	}
}

func settingsPath(configPath, name string) (string, error) {
	if configPath != "" {
		return filepath.Abs(configPath)
	}
	folder, err := defaultFolder()
	if err != nil {
		return "", wrongUse(fmt.Errorf("%w, or name a settings file with --config", err))
	}
	return filepath.Join(folder, name), nil
}

func defaultFolder() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return "", fmt.Errorf("HOME is %q, so Tsune cannot find its folder ~/.tsune; set HOME to an absolute path", home)
	}
	folder := filepath.Join(home, ".tsune")
	if link := strictyaml.BrokenLink(folder); link != nil {
		return "", fmt.Errorf("%w; correct the link", link)
	}
	return folder, nil
}

func makeDefaultFolder() (made bool, err error) {
	folder, err := defaultFolder()
	if err != nil {
		return false, err
	}
	err = os.Mkdir(folder, 0o700)
	made = err == nil
	if errors.Is(err, fs.ErrExist) {
		// The folder of a person can be a link, such as one to their dotfiles.
		var info fs.FileInfo
		if info, err = os.Stat(folder); err == nil && !info.IsDir() {
			err = fmt.Errorf("%s is not a folder", folder)
		}
	}
	if err != nil {
		return false, fmt.Errorf("make the folder of Tsune: %w", err)
	}
	return made, nil
}

func checkConfigFlag(command *cobra.Command, path string) error {
	if path == "" {
		return errors.New("--config is empty; name a settings file, or leave out --config to use ~/.tsune")
	}
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		return nil
	}
	name := configFile
	_, names, _ := strings.Cut(command.CommandPath(), " ")
	switch first, _, _ := strings.Cut(names, " "); first {
	case "init":
		return initTakesFolder(path)
	case "runner", "kubernetes":
		name = runnerFile
	}
	return fmt.Errorf("--config takes a file, and %s is a folder; use%s", path, configFlag(filepath.Join(path, name)))
}

func configFlag(configPath string) string {
	if configPath == "" {
		return ""
	}
	return " --config " + shellWord(configPath)
}

// configFlagFor is empty for the file that a command reads without --config.
func configFlagFor(settings string) string {
	if usual, err := settingsPath("", configFile); err == nil && settings == usual {
		return ""
	}
	return configFlag(settings)
}

func shellWord(text string) string {
	if plainInShell.MatchString(text) {
		return text
	}
	return "'" + strings.ReplaceAll(text, "'", `'\''`) + "'"
}
