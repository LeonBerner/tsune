package agentrunner

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/LeonBerner/tsune/internal/sandbox"
)

// certificateVariables name files and folders whose certificates the runner trusts itself, and copies into a run.
var certificateVariables = []string{"SSL_CERT_FILE", "SSL_CERT_DIR", "NODE_EXTRA_CA_CERTS"}

// folderOfCertificates also reads a list, because SSL_CERT_DIR can have one.
func folderOfCertificates(steps sandbox.Changeable, value string) string {
	for _, path := range filepath.SplitList(value) {
		if folder := steps.Folder(path); path != "" && folder != "" {
			return folder
		}
	}
	return ""
}

func (s Settings) changeableBySteps() sandbox.Changeable {
	if !s.Local() || !s.Sandbox.Enabled {
		return sandbox.Changeable{}
	}
	return sandbox.NewChangeable(s.Sandbox.Write)
}

// TakeOwnEnvironment leaves what a step can change out of the environment of this process, and keeps it for the
// steps. Call it before this process starts one of its programs, and name those that it finds by itself.
func (s Settings) TakeOwnEnvironment(programs ...string) (Settings, error) {
	if s.whole != nil {
		return s, nil
	}
	steps := s.changeableBySteps()
	s.whole = map[string]string{"PATH": os.Getenv("PATH")}
	own := sandbox.NewPrograms(os.Getenv("PATH"), steps)
	if len(own.LeftOut()) > 0 {
		if err := os.Setenv("PATH", own.Path()); err != nil {
			return Settings{}, err
		}
	}
	for _, name := range certificateVariables {
		if s.whole[name] = os.Getenv(name); folderOfCertificates(steps, s.whole[name]) != "" {
			if err := os.Unsetenv(name); err != nil {
				return Settings{}, err
			}
		}
	}
	for _, name := range programs {
		program, err := exec.LookPath(name)
		if err == nil {
			program, err = filepath.Abs(program)
		}
		if err != nil {
			continue
		}
		if err := own.Check(program); err != nil {
			return Settings{}, fmt.Errorf("sandbox.write: %w, and Tsune starts it with its own rights. Install %s outside of that folder, or name a narrower folder", err, name)
		}
	}
	return s, nil
}

// LookPath finds a program that a step can start.
func (s Settings) LookPath(name string) (string, error) {
	return sandbox.NewPrograms(s.ownEnvironment().lookup("PATH"), sandbox.Changeable{}).Find(name)
}

// ownEnvironment has two readings of the environment that the runner started with. Steps get the whole PATH.
type ownEnvironment struct {
	programs     *sandbox.Programs
	certificates map[string]string
	whole        map[string]string
}

func (s Settings) ownEnvironment() ownEnvironment {
	own := ownEnvironment{whole: s.whole, certificates: map[string]string{}}
	steps := s.changeableBySteps()
	own.programs = sandbox.NewPrograms(own.lookup("PATH"), steps)
	for _, name := range certificateVariables {
		if path := own.lookup(name); folderOfCertificates(steps, path) != "" {
			own.certificates[name] = path
		}
	}
	return own
}

func (e ownEnvironment) lookup(name string) string {
	if value, kept := e.whole[name]; kept {
		return value
	}
	return os.Getenv(name)
}

func (e ownEnvironment) ofRuns(name string) string {
	if _, left := e.certificates[name]; left {
		return ""
	}
	return e.lookup(name)
}

func (e ownEnvironment) warn(log io.Writer, settings Settings) {
	var left []string
	for _, folder := range e.programs.LeftOut() {
		left = append(left, folder+" in PATH")
	}
	for _, name := range certificateVariables {
		if path, found := e.certificates[name]; found {
			left = append(left, path+" in "+name)
		}
	}
	if len(left) > 0 {
		fmt.Fprintf(log, "tsune: warning: steps can change %s, because of sandbox.write. So Tsune itself starts no program from there, and reads no certificate there. Steps still get the whole PATH. Name a narrower folder in sandbox.write, or use another place for these\n", strings.Join(left, ", "))
	}
	programs := []string{"git", "ps", "gh"}
	if settings.WarmWorkspaces {
		programs = append(programs, "cp")
	}
	if slices.Contains(settings.Env, "OPENAI_API_KEY") {
		programs = append(programs, "codex")
	}
	for _, name := range programs {
		var changeable *sandbox.ChangeableError
		if _, err := e.programs.Find(name); errors.As(err, &changeable) {
			fmt.Fprintf(log, "tsune: warning: %s, so Tsune itself does without %s. Install it in another folder of PATH\n", changeable, name)
		}
	}
}
