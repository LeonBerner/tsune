package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"github.com/LeonBerner/tsune/internal/agentrunner"
	"github.com/LeonBerner/tsune/internal/identity"
	"github.com/LeonBerner/tsune/internal/platform/termtext"
	"github.com/spf13/cobra"
)

// scripts/setup-vm.sh reads these words.
const (
	tokenPresent   = "present"
	tokenMissing   = "missing"
	tokenElsewhere = "elsewhere"
)

var oneToken = regexp.MustCompile(`^` + identity.TokenPrefix + `[0-9A-Za-z]{1,1000}$`)

var currentUser = os.Geteuid

func newSetTokenCommand(options *commandOptions) *cobra.Command {
	var check bool
	command := &cobra.Command{
		Use:   "set-token",
		Short: "Save the token of this runner, which it reads from stdin",
		Long: "Read one token from stdin, and save it in the file that token_file in runner.yaml names. The new token replaces the old one. " +
			"Make the token on the machine of the control plane with tsune token create <name> --runner. Restart the runner after this command.\n\n" +
			"With --check, change nothing and print one word:\n" +
			"  present    the runner has a token\n" +
			"  missing    the runner has no token\n" +
			"  elsewhere  control_plane names another machine, so only a token of that machine works",
		Args: cobra.NoArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			settings, err := loadRunnerConfig(options)
			if err != nil {
				return err
			}
			if check {
				word, err := findRunnerToken(settings)
				if err != nil {
					return err
				}
				fmt.Fprintln(options.stdout, word)
				return nil
			}
			return setRunnerToken(command.Context(), options, settings)
		},
	}
	command.Flags().BoolVar(&check, "check", false, "change nothing, and print present, missing or elsewhere")
	return command
}

func findRunnerToken(settings agentrunner.Settings) (word string, err error) {
	if !namesThisMachine(settings.ControlPlane) {
		return tokenElsewhere, nil
	}
	exists, err := checkTokenPath(settings.TokenFile)
	if err != nil {
		return "", err
	}
	if !exists {
		return tokenMissing, nil
	}
	if _, err := settings.Token(); err != nil {
		return "", err
	}
	return tokenPresent, nil
}

func setRunnerToken(ctx context.Context, options *commandOptions, settings agentrunner.Settings) error {
	path := settings.TokenFile
	if _, err := checkTokenPath(path); err != nil {
		return err
	}
	stdin := fromStdin
	text, err := textSource{name: "token", argument: &stdin}.read(ctx, options)
	if err != nil {
		return err
	}
	token := strings.TrimSpace(text)
	if !oneToken.MatchString(token) {
		return fmt.Errorf("stdin does not hold one token, which is one word that starts with %s; the old token did not change", identity.TokenPrefix)
	}
	if options.configPath == "" {
		if _, err := makeDefaultFolder(); err != nil {
			return err
		}
	}
	if err := prepareRunnerState(options, settings); err != nil {
		return err
	}
	folder := filepath.Dir(path)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return fmt.Errorf("make the folder of the token file: %w", err)
	}
	unlock, err := lockDirectory(ctx, folder)
	if err != nil {
		return err
	}
	defer unlock()
	if err := writePrivateFile(path, temporaryFor(path), func() (string, error) { return token, nil }); err != nil {
		return err
	}
	fmt.Fprintf(options.stdout, "saved %s\n", termtext.OneLine(path))
	return nil
}

func namesThisMachine(controlPlane string) bool {
	parsed, err := url.Parse(controlPlane)
	if err != nil {
		return false
	}
	address, err := netip.ParseAddr(parsed.Hostname())
	return strings.EqualFold(parsed.Hostname(), "localhost") || err == nil && address.IsLoopback()
}

func checkTokenPath(path string) (exists bool, err error) {
	if err := checkLinks(filepath.Dir(path)); err != nil {
		return false, err
	}
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		return false, unusableToken{path, "is a link; delete it, or name another file in token_file"}
	case !info.Mode().IsRegular():
		return false, unusableToken{path, "is not a regular file; name another file in token_file"}
	}
	return true, nil
}

// checkLinks also follows each link, because a link of this account can lead through one of another account.
func checkLinks(folder string) error {
	const separator = string(filepath.Separator)
	place := separator
	for rest := strings.Split(folder, separator); len(rest) > 0; {
		next := filepath.Join(place, rest[0])
		rest = rest[1:]
		info, err := os.Lstat(next)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if info.Mode()&fs.ModeSymlink == 0 {
			place = next
			continue
		}
		if owner, known := info.Sys().(*syscall.Stat_t); !known || owner.Uid != 0 && int(owner.Uid) != currentUser() {
			return fmt.Errorf("%s is a link of another account, so that account decides where the token goes; name another file in token_file", next)
		}
		if _, err := os.Stat(next); err != nil {
			return fmt.Errorf("%s is a link that Tsune cannot follow; correct the link: %w", next, err)
		}
		target, err := os.Readlink(next)
		if err != nil {
			return err
		}
		if filepath.IsAbs(target) {
			place = separator
		}
		rest = append(strings.Split(target, separator), rest...)
	}
	return nil
}
