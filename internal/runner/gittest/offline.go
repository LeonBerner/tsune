package gittest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Offline puts a git first on the PATH that reaches no forge over the network, except through a proxy
// that a test names. It gives the folder to remove after the tests.
func Offline() (folder string, err error) {
	git, err := exec.LookPath("git")
	if err != nil {
		return "", err
	}
	if folder, err = os.MkdirTemp("", "tsune-git-offline-"); err != nil {
		return "", err
	}
	script := fmt.Sprintf(`#!/bin/sh
[ -n "$HTTPS_PROXY$https_proxy" ] || export HTTPS_PROXY=http://127.0.0.1:9 https_proxy=http://127.0.0.1:9 no_proxy=127.0.0.1,localhost
[ -n "$http_proxy" ] || export http_proxy=http://127.0.0.1:9
exec '%s' "$@"
`, git)
	if err := os.WriteFile(filepath.Join(folder, "git"), []byte(script), 0o755); err != nil {
		return folder, err
	}
	return folder, os.Setenv("PATH", folder+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// Redirect is environment with a git that finds the repository at address in origin.
func Redirect(environment []string, address, origin string) []string {
	count := 0
	for _, entry := range environment {
		if value, found := strings.CutPrefix(entry, "GIT_CONFIG_COUNT="); found {
			count, _ = strconv.Atoi(value)
		}
	}
	return append(slices.Clone(environment),
		fmt.Sprintf("GIT_CONFIG_COUNT=%d", count+1), fmt.Sprintf("GIT_CONFIG_KEY_%d=url.%s.insteadOf", count, origin), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", count, address))
}
