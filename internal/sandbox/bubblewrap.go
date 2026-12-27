package sandbox

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

var bubblewrap = backend{
	launcher: bubblewrapLauncher,
	try:      tryBubblewrap,
	systemPaths: func() []string {
		return []string{"/usr", "/bin", "/sbin", "/lib", "/lib32", "/lib64", "/libx32", "/etc", "/opt"}
	},
	hostEngines: []string{
		"/run/docker.sock", "/var/run/docker.sock", "/run/containerd", "/run/podman",
		// Rootless Docker and Podman keep theirs in the user's runtime directory.
		filepath.Join("/run/user", strconv.Itoa(os.Getuid()), "docker.sock"),
		filepath.Join("/run/user", strconv.Itoa(os.Getuid()), "podman"),
	},
	wrap: bubblewrapCommand,
	// A denied path is absent, so the step's own error names it.
	watch:      func(Policy) func(bool) string { return func(bool) string { return "" } },
	ownNetwork: true,
}

// A runner that runs as root would keep every capability inside, so they are dropped. The flags
// leave out --die-with-parent. bwrap dies on the SIGTERM that stops a step that timed out, and the
// flag would then kill the step before it could clean up.
var bubblewrapNamespaces = []string{"--unshare-all", "--cap-drop", "ALL"}

// Every path is an argument of its own, so no path can change another flag. Each mount covers those
// before it, so the denials come last.
func bubblewrapCommand(launcher string, p Policy, command []string) []string {
	args := append([]string{launcher}, bubblewrapNamespaces...)
	var mounted []string
	for _, path := range p.Read {
		// A system directory that links elsewhere, such as /bin to usr/bin,
		// stays a link.
		if target, err := os.Readlink(path); err == nil {
			args = append(args, "--symlink", target, path)
			continue
		}
		if moved(path) {
			continue
		}
		args = append(args, "--ro-bind-try", path, path)
		mounted = append(mounted, path)
	}
	// A step can replace a folder in another folder of Write, so only the outer one gets a mount.
	for _, path := range covering(p.Write) {
		if moved(path) {
			continue
		}
		args = append(args, "--bind-try", path, path)
		mounted = append(mounted, path)
	}
	// A mount point cannot be renamed or removed, so each held folder and each
	// pin is mounted on itself.
	folders := slices.Concat(p.Held, p.aboveEngines())
	slices.Sort(folders)
	for _, path := range slices.Compact(folders) {
		if info, err := os.Lstat(path); err == nil && info.IsDir() && !moved(path) && p.closedAbove(path) == "" {
			args = append(args, "--bind", path, path)
		}
	}
	args = append(args, p.hide(p.Protect, mounted)...)
	// The first pin is the run, which this opens again below a protected folder.
	for _, path := range p.Pinned {
		args = append(args, "--bind", path, path)
	}
	for _, path := range p.ReadOnly {
		args = append(args, "--ro-bind", path, path)
	}
	args = append(args, "--proc", "/proc", "--dev", "/dev")
	args = append(args, p.hide(p.Deny, mounted)...)
	// Without this, a step could write the empty root that holds the mounts.
	args = append(args, "--remount-ro", "/", "--")
	return append(args, command...)
}

func (p Policy) aboveEngines() []string {
	var engines []string
	for _, engine := range p.Deny {
		if _, err := os.Lstat(engine); err == nil {
			engines = append(engines, engine)
		}
	}
	return slices.DeleteFunc(slices.Clone(p.Kept), func(folder string) bool {
		return !slices.ContainsFunc(engines, func(engine string) bool { return within(engine, folder) })
	})
}

func moved(path string) bool {
	resolved, err := filepath.EvalSymlinks(path)
	return err == nil && resolved != path
}

// bwrap runs as the user of the step, and cannot mount below a folder that this user cannot pass.
func (p Policy) closedAbove(path string) string {
	if p.user == nil {
		return ""
	}
	return closedAbove(path, p.user)
}

func (p Policy) hide(paths, mounted []string) []string {
	var args []string
	for _, path := range paths {
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			continue
		}
		resolved = cmp.Or(p.closedAbove(resolved), resolved)
		// Only a path the step could otherwise reach is hidden. A mount on
		// any other would make its mount point in a directory of the host.
		if !slices.ContainsFunc(mounted, func(directory string) bool { return within(resolved, directory) }) {
			continue
		}
		if info, err := os.Stat(resolved); err == nil && info.IsDir() {
			args = append(args, "--tmpfs", resolved)
		} else {
			args = append(args, "--ro-bind", "/dev/null", resolved)
		}
	}
	return args
}

func bubblewrapLauncher() (string, error) {
	launcher, err := exec.LookPath("bwrap")
	if errors.Is(err, exec.ErrDot) || (err == nil && !filepath.IsAbs(launcher)) {
		return "", fmt.Errorf("sandbox: PATH finds bwrap at %s, relative to the working directory. Name its directory on PATH by an absolute path, or set sandbox.enabled: false in runner.yaml", launcher)
	}
	if err != nil {
		return "", errors.New("sandbox: bwrap is not on PATH. Install the bubblewrap package, or set sandbox.enabled: false in runner.yaml")
	}
	return launcher, nil
}

// tryBubblewrap also opens the ports that each step gets. Root can make namespaces where another user cannot,
// so it runs as the user of the steps.
func tryBubblewrap(s *Sandbox) error {
	args, files, cleanup := []string{s.launcher, "--version"}, []*os.File(nil), func() {}
	if ports := s.network.ports(); len(ports) > 0 {
		for _, closed := range slices.Concat(s.protected(), follow(s.deny)) {
			if within(s.program, closed) {
				return fmt.Errorf("sandbox: no step can read %s, because it is in %s. Each step starts through this program, so install it in another folder", s.program, closed)
			}
		}
		var err error
		if args, files, cleanup, err = openPorts(s.program, ports, args, nil); err != nil {
			return err
		}
	}
	defer cleanup()
	options := append(slices.Clone(bubblewrapNamespaces), "--ro-bind", "/", "/", "--proc", "/proc", "--dev", "/dev", "--")
	command := exec.Command(s.launcher, append(options, args...)...)
	command.ExtraFiles = files
	command.SysProcAttr = &syscall.SysProcAttr{Credential: s.user}
	output, err := command.CombinedOutput()
	if err == nil {
		return nil
	}
	reason := cmp.Or(strings.TrimSpace(string(output)), err.Error())
	return fmt.Errorf("sandbox: %s cannot sandbox steps (%s). %s Fix the cause, or set sandbox.enabled: false in runner.yaml", s.launcher, reason, bubblewrapCause(reason))
}

func bubblewrapCause(reason string) string {
	for _, cause := range []struct {
		words   []string
		meaning string
	}{
		{[]string{"RTM_NEWADDR", "uid map"}, "On Ubuntu, AppArmor stops it: kernel.apparmor_restrict_unprivileged_userns=1 allows user namespaces only to a program with an AppArmor profile that permits them. Add such a profile for bwrap."},
		{[]string{"ENOSPC", "_namespaces exceeded"}, "This machine allows no more namespaces: user.max_net_namespaces or another limit in user.max_*_namespaces is too low."},
		{[]string{"No permissions to creat", "Failed to make / slave"}, "The kernel allows no user namespaces: kernel.unprivileged_userns_clone=0 turns them off, and so do the default options of a container. A container needs the security options seccomp=unconfined, apparmor=unconfined and systempaths=unconfined."},
		{[]string{"mount proc"}, "bwrap must mount /proc. The settings ProtectKernelTunables and ProtectKernelLogs of systemd prevent that, and so does a container without the security option systempaths=unconfined."},
		{[]string{"execvp"}, "The user of the steps cannot start this program. Install it in a folder that each user can open, such as /usr/local/bin."},
	} {
		if slices.ContainsFunc(cause.words, func(words string) bool { return strings.Contains(reason, words) }) {
			return cause.meaning
		}
	}
	return "bwrap needs user namespaces, a network namespace for each step and a new /proc."
}
