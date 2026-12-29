package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"

	"github.com/LeonBerner/tsune/internal/agentrunner"
	"github.com/LeonBerner/tsune/internal/config"
	"github.com/LeonBerner/tsune/internal/controlplane"
	"github.com/LeonBerner/tsune/internal/database/dsn"
	"github.com/LeonBerner/tsune/internal/identity"
	"github.com/LeonBerner/tsune/internal/runnerconfig"
)

// The slash keeps it apart from each runner with a token, because the name of a token has none.
const ownRunnerName = "tsune/start"

// ownRunner is the runner of tsune start. Like each other runner, it talks to the server only through
// the runner protocol.
type ownRunner struct {
	path          string
	withoutRunner string
	settings      agentrunner.Settings
	lock          io.Closer

	people   []net.Listener
	listener net.Listener
	token    string
	daemon   *agentrunner.Daemon
}

func runsSteps(role controlplane.Role, tsuneConfig config.Config, flags startFlags) bool {
	return role == controlplane.RoleAll && !dsn.IsPostgres(tsuneConfig.Server.Database) && !flags.noRunner
}

// readOwnRunner comes before Tsune starts its first program, because an earlier step can change a folder of PATH.
func readOwnRunner(options *commandOptions, tsuneConfig config.Config, log io.Writer) (*ownRunner, error) {
	own := &ownRunner{path: filepath.Join(filepath.Dir(tsuneConfig.Path()), runnerFile), withoutRunner: "tsune start --no-runner" + configFlag(options.configPath)}
	settings, err := runnerconfig.LoadOptional(own.path)
	if err != nil {
		return nil, own.cannotRun(err)
	}
	if settings, err = closeOwnPaths(log, settings, own.path, tsuneConfig.FactoryFolder()); err != nil {
		return nil, own.cannotRun(err)
	}
	programs := []string{"gh"}
	if app := tsuneConfig.GitHub.App; app != nil && len(app.PrivateKeyCommand) > 0 {
		programs = append(programs, app.PrivateKeyCommand[0])
	}
	if own.settings, err = settings.TakeOwnEnvironment(programs...); err != nil {
		return nil, own.cannotRun(err)
	}
	return own, nil
}

// hold comes before the first write in the folder, so that a second start changes nothing there.
func (r *ownRunner) hold(options *commandOptions, tsuneConfig config.Config) (err error) {
	paths := tsuneConfig.OwnPaths()
	r.settings.Sandbox.Deny = append(r.settings.Sandbox.Deny, paths.Private...)
	r.settings.Sandbox.Unwritable = append(r.settings.Sandbox.Unwritable, paths.Unwritable...)
	if err := prepareStateFor(tsuneConfig.Path(), stateMode(r.settings), r.settings.DataDirectory); err != nil {
		return err
	}
	r.lock, err = r.settings.Lock()
	if url, notRunning := readControlPlaneURL(options.configPath); errors.Is(err, agentrunner.ErrDataDirectoryInUse) && notRunning == nil {
		return fmt.Errorf("a Tsune already runs in this folder, %s, at %s, and its runner uses %s. Stop it before you start it again, or give a second Tsune a folder of its own with --config", filepath.Dir(r.path), url, r.settings.DataDirectory)
	}
	if err != nil {
		return r.cannotRun(err)
	}
	return nil
}

func (r *ownRunner) cannotRun(err error) error {
	return fmt.Errorf("tsune start also runs the steps of jobs, and it cannot: %s: %w\nCorrect this, or run %s for a server that runs no steps", r.path, err, r.withoutRunner)
}

// connect also opens the addresses of the server, because no step may reach them.
func (r *ownRunner) connect(ctx context.Context, options *commandOptions, tsuneConfig config.Config, log io.Writer) (err error) {
	if r.token, err = identity.NewToken(); err != nil {
		return err
	}
	if r.people, err = controlplane.Listen(tsuneConfig.Server.Listen, holdsLoopback); err != nil {
		return err
	}
	if r.listener, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
		return fmt.Errorf("listen for the runner of tsune start: %w", err)
	}
	settings, err := r.settings.ConnectedTo(r.server(tsuneConfig))
	if err != nil {
		return r.cannotRun(err)
	}
	settings, exported := settings.WithExportedKeys(os.Getenv)
	for _, key := range exported {
		fmt.Fprintf(log, "tsune: the agents use %s from the environment, and it goes only to %s\n", key.Name, strings.Join(key.Hosts, " and "))
	}
	logged := *options
	logged.stderr = log
	if r.daemon, err = newDaemon(ctx, &logged, settings, r.path); err != nil {
		return r.cannotRun(err)
	}
	return nil
}

func (r *ownRunner) server(tsuneConfig config.Config) agentrunner.ServerOfRunner {
	server := agentrunner.ServerOfRunner{
		URL:       controlPlaneURL(r.listener.Addr().String(), false),
		Addresses: []string{agentrunner.AddressOf(controlPlaneURL(r.people[0].Addr().String(), false))},
		Token:     r.token,
	}
	if public := agentrunner.AddressOf(tsuneConfig.Server.PublicURL); public != "" {
		server.Addresses = append(server.Addresses, public)
	}
	if tsuneConfig.GitHub.App == nil {
		server.GitHubToken, _ = tsuneConfig.GitHub.Token(os.Getenv)
	}
	return server
}

func (r *ownRunner) options() []controlplane.Option {
	return []controlplane.Option{controlplane.WithListeners(r.people), controlplane.WithRunner(r.listener, ownRunnerName, r.token)}
}

func (r *ownRunner) close() {
	for _, listener := range r.people {
		_ = listener.Close()
	}
	if r.listener != nil {
		_ = r.listener.Close()
	}
	if r.lock != nil {
		_ = r.lock.Close()
	}
}
