package cli

import (
	"context"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/LeonBerner/tsune/internal/tui"
)

const (
	// Some programs that open a page go on for as long as the browser does.
	timeToOpen = 3 * time.Second
	// A person can read all of an address of this length before they follow it.
	longestPage = 300
)

// The address of a pull request needs no other signs, and one with them could hide a part or mean something to a shell.
var signsOfPage = regexp.MustCompile(`^[A-Za-z0-9.:/_~\[\]-]+$`)

// passedToBrowser has no name that can hold a secret, because other processes can read what a new program gets.
var passedToBrowser = []string{
	"HOME", "PATH", "USER", "LOGNAME", "SHELL", "TMPDIR", "TZ", "LANG", "LANGUAGE", "DISPLAY", "WAYLAND_DISPLAY", "XAUTHORITY",
	"DBUS_SESSION_BUS_ADDRESS", "DESKTOP_SESSION", "KDE_FULL_SESSION", "KDE_SESSION_VERSION", "GNOME_DESKTOP_SESSION_ID", "BROWSER",
	"XDG_CONFIG_DIRS", "XDG_CONFIG_HOME", "XDG_CURRENT_DESKTOP", "XDG_DATA_DIRS", "XDG_DATA_HOME", "XDG_RUNTIME_DIR", "XDG_SESSION_TYPE",
	"WSL_DISTRO_NAME", "WSL_INTEROP",
}

type browserOfPerson struct {
	system string
	limit  time.Duration
}

func newBrowser() browserOfPerson { return browserOfPerson{runtime.GOOS, timeToOpen} }

func (b browserOfPerson) Open(ctx context.Context, address string) tui.Opening {
	if !isPage(address) {
		return tui.Opening{Unsafe: true, Reason: "Tsune opens only a plain https address of a page"}
	}
	if slices.ContainsFunc([]string{"SSH_CONNECTION", "SSH_CLIENT", "SSH_TTY"}, isSet) {
		return tui.Opening{Reason: "Tsune opens no browser over SSH"}
	}
	name := "xdg-open"
	if b.system == "darwin" {
		name = "open"
	} else if !isSet("DISPLAY") && !isSet("WAYLAND_DISPLAY") {
		return tui.Opening{Reason: "There is no display for a browser"}
	}
	program, err := exec.LookPath(name)
	if err != nil || !filepath.IsAbs(program) {
		return tui.Opening{Reason: "Tsune did not find the program " + name}
	}
	return b.runs(ctx, name, program, address)
}

// runs leaves the program alone after the limit and after the end of tsune.
func (b browserOfPerson) runs(ctx context.Context, name, program, address string) tui.Opening {
	command := exec.Command(program, address)
	command.Env = environmentOfBrowser(os.Environ())
	// The program of macOS prefers a file with the name of the address, and an agent can write one into a workspace.
	command.Dir = "/"
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := command.Start(); err != nil {
		return tui.Opening{Reason: "The program " + name + " did not start"}
	}
	ended := make(chan error, 1)
	go func() { ended <- command.Wait() }()
	select {
	case err := <-ended:
		if err != nil {
			return tui.Opening{Reason: "The program " + name + " did not open the page"}
		}
	case <-time.After(b.limit):
	case <-ctx.Done():
	}
	return tui.Opening{Opened: true}
}

func isSet(name string) bool { return os.Getenv(name) != "" }

// isPage takes http only for this machine, because each forge of Tsune has https.
func isPage(address string) bool {
	if len(address) > longestPage || !signsOfPage.MatchString(address) {
		return false
	}
	page, err := url.Parse(address)
	if err != nil || page.Hostname() == "" || page.User != nil || strings.Trim(page.Path, "/") == "" {
		return false
	}
	return page.Scheme == "https" || page.Scheme == "http" && isThisMachine(page.Hostname())
}

func isThisMachine(host string) bool {
	address, err := netip.ParseAddr(host)
	return strings.EqualFold(host, "localhost") || err == nil && address.IsLoopback()
}

func environmentOfBrowser(all []string) []string {
	return slices.DeleteFunc(slices.Clone(all), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return !slices.Contains(passedToBrowser, name) && !strings.HasPrefix(name, "LC_")
	})
}
