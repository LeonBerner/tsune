package agentrunner

import (
	"fmt"
	"path/filepath"

	"github.com/LeonBerner/tsune/internal/runner"
	"github.com/LeonBerner/tsune/internal/sandbox"
)

// checkCopies refuses what no step can read, and what a step can exchange for a link while the runner copies it.
func (l Login) checkCopies(options sandbox.Options) error {
	if !l.Enabled {
		return nil
	}
	for _, path := range l.Copy {
		path = filepath.Join(options.Home, path)
		if conflict := options.Conflict(path); conflict != "" {
			return fmt.Errorf("login.copy: %s. Name another path", conflict)
		}
		if folder := options.ChangedThrough(path); folder != "" {
			return fmt.Errorf("login.copy: a step can change %s while the runner copies it, because sandbox.write has %s. Remove the path from login.copy, or name another folder in sandbox.write", path, folder)
		}
	}
	for _, file := range runner.LoginFiles {
		file = filepath.Join(options.Home, filepath.FromSlash(file))
		if folder := options.ChangedThrough(file); folder != "" {
			return fmt.Errorf("login: a step can change %s while the runner copies it, because sandbox.write has %s. Name another folder in sandbox.write, or remove login", file, folder)
		}
	}
	return nil
}
