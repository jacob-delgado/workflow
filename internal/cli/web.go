// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"runtime"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jacob-delgado/workflow/internal/buildinfo"
	"github.com/jacob-delgado/workflow/internal/cli/cmdkit"
	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/handover"
	"github.com/jacob-delgado/workflow/internal/tui"
	"github.com/jacob-delgado/workflow/internal/web"
	"github.com/jacob-delgado/workflow/internal/webserver"
	"github.com/jacob-delgado/workflow/internal/webserver/edge"
	"github.com/jacob-delgado/workflow/internal/wiring"
)

// RunWeb starts the local web server and blocks until the context is canceled.
// What it says about the server goes to notes, stderr: the server has no
// artifact for stdout to carry.
type RunWeb func(
	ctx context.Context, cfg config.Config, deps webserver.Deps, info webserver.Info, notes io.Writer,
) error

// RunWebAt is the web server that serves where at says. It is WebServerAt in
// production and a fake in tests, so the --web, --port and --socket flags'
// wiring can be exercised without binding a port.
type RunWebAt func(at WebAt) RunWeb

// WebAt is where the web server serves: on the loopback address Addr and,
// with Socket, on a Unix socket too, in the directory Dir names, where the
// files agent sessions are handed over in go. A nil Dir hands none over and
// makes no socket.
type WebAt struct {
	Addr   string
	Socket bool
	Dir    func() (string, error)
}

// defaultWebPort is the port --web serves on when --port is not given.
const defaultWebPort = webserver.DefaultPort

// WebServerAt is the web server, built over the seams and served on addr until
// the context is canceled, under a session it makes as it starts. It says
// where it serves only once it holds the port, naming the port it bound, so a
// port another program holds is a failure rather than a claim, and port 0
// names the port the system chose; the address it prints carries the session,
// which only a request that presents it gets past. With where.Socket, it
// serves a Unix socket too, named for its port, in the directory where.Dir
// names,
// where the files of the agent sessions its owner hands over go, each taken
// away as the server stops. Production serves only a
// webserver.LoopbackAddr, through NewRootCmd; a test hands it port 0. The
// handler reads the configuration file cfg came from once more, so it starts
// from an edit made since, with that edit's revision. Building it fails when
// the embedded spec cannot load, a build defect, or when that file cannot be
// read again. Each failure the server answers as internal goes to notes, a
// line each, its cause's own lines joined by "; " and every credential masked
// that the configuration in effect when it failed holds.
func WebServerAt(where WebAt) RunWeb {
	return func(
		ctx context.Context, cfg config.Config, deps webserver.Deps, info webserver.Info, notes io.Writer,
	) error {
		deps.Unexpected = func(inEffect config.Config, err error) {
			lines := strings.FieldsFunc(inEffect.RedactText(err.Error()), func(r rune) bool { return r == '\n' || r == '\r' })
			fmt.Fprintf(notes, "workflow web: %s\n", strings.Join(lines, "; "))
		}

		served, err := listenAt(ctx, where)
		if err != nil {
			return err
		}

		session := edge.NewSession()
		access := webserver.Access{
			Sessions: edge.NewSessions(ctx, session), URL: "http://" + served.port.Addr().String(),
			Socket: served.socketPath, Files: handover.NewRun(where.dir()),
		}
		world := webserver.World{Deps: deps, Config: cfg, Info: info}

		handler, err := webserver.Handler(ctx, world, web.Assets(), access)
		if err != nil {
			return errors.Join(fmt.Errorf("building the web server: %w", err), served.close())
		}

		fmt.Fprintf(notes, "workflow web: serving %s — press Ctrl+C to stop\n", session.Address(served.port.Addr().String()))
		served.sayTheSocket(notes)

		// An agent session ends with the run, so no file handed over
		// outlives it carrying a token the next run never made.
		return errors.Join(webserver.ServeBeside(ctx, served.port, served.socket, handler), access.Files.RemoveAll())
	}
}

// listening is where the web server listens: the loopback port, and the
// Unix socket where one was asked for, nil where none was.
type listening struct {
	port       net.Listener
	socket     net.Listener
	socketPath string
}

// listenAt listens where it is told: on its loopback address, and on a
// socket beside the files agent sessions are handed over in when it asks for
// one, named for the port it holds.
func listenAt(ctx context.Context, where WebAt) (listening, error) {
	port, err := new(net.ListenConfig).Listen(ctx, "tcp", where.Addr)
	if err != nil {
		return listening{}, fmt.Errorf("serving the web API: %w", err)
	}

	if !where.Socket {
		return listening{port: port, socket: nil, socketPath: ""}, nil
	}

	socketPath, socket, err := listenOnSocket(ctx, where, portOf(port))
	if err != nil {
		return listening{}, errors.Join(err, port.Close())
	}

	return listening{port: port, socket: socket, socketPath: socketPath}, nil
}

// listenOnSocket listens on the socket of the run holding port, in the
// directory where names.
func listenOnSocket(ctx context.Context, where WebAt, port int) (string, net.Listener, error) {
	dir, err := where.dir()()
	if err != nil {
		return "", nil, fmt.Errorf("serving the web API on a socket: %w", err)
	}

	socketPath, err := handover.Socket(dir, port)
	if err != nil {
		return "", nil, fmt.Errorf("serving the web API on a socket: %w", err)
	}

	socket, err := new(net.ListenConfig).Listen(ctx, "unix", socketPath)
	if err != nil {
		return "", nil, fmt.Errorf("serving the web API on a socket: %w", err)
	}

	return socketPath, socket, nil
}

// portOf is the port listener holds. A TCP listener's address is a
// *net.TCPAddr, whatever it was asked to listen on.
func portOf(listener net.Listener) int {
	held, _ := listener.Addr().(*net.TCPAddr)

	return held.Port
}

// close stops listening, for a server that will not be served.
func (l listening) close() error {
	closed := []error{l.port.Close()}
	if l.socket != nil {
		closed = append(closed, l.socket.Close())
	}

	err := errors.Join(closed...)
	if err != nil {
		return fmt.Errorf("closing what the web server listened on: %w", err)
	}

	return nil
}

// sayTheSocket says on notes where the socket is, where there is one.
func (l listening) sayTheSocket(notes io.Writer) {
	if l.socket != nil {
		fmt.Fprintf(notes, "workflow web: and on the socket %s, a request there sending Host: localhost\n", l.socketPath)
	}
}

// WebDeps hands the web server the interface's seam groups whole, with the
// keymap the interface checks and binds, so a seam a group gains reaches the
// server with no edit here. They are the same seams, which is why the web
// server is another consumer of the wiring rather than a second
// implementation.
func WebDeps(deps tui.Deps) webserver.Deps {
	return webserver.Deps{
		Jira: deps.Jira, Git: deps.Git, Forge: deps.Forge, Messaging: deps.Messaging, Hooks: deps.Hooks,
		Store: deps.Store, Tasks: deps.Tasks, Repositories: deps.Repositories, Settings: deps.Settings,
		Clock: deps.Clock, CheckKeys: tui.CheckKeys, KeyActions: tui.KeyActions, PaneSections: tui.PaneSections,
		Credentials: deps.Credentials,
	}
}

// webSetupStep names the page's own way to set up a first file, beside
// config init.
const webSetupStep = "Set one up in Settings, on the page served below."

// serveWeb serves the web interface over conn through the server serveAt
// makes on the loopback port flags name, first saying when the configuration
// did not load cleanly — or, with no file, the ways to set one up, as every
// surface names them — and hands the server the wiring's control over the
// forge settings a save in Settings changes, and a way to reach another
// directory, wired as this one was, for a switch.
func serveWeb(cmd *cobra.Command, conn cmdkit.Connection, serveAt RunWebAt, flags cmdkit.RootFlags) error {
	switch {
	case errors.Is(conn.LoadErr, config.ErrNotFound):
		cmdkit.NotesOf(cmd).Note(config.NoConfigHeadline + "\n\n" + webSetupStep + "\n" + config.InitStep + "\n" +
			config.DoctorStep + "\n")
	case conn.LoadErr != nil:
		cmdkit.NotesOf(cmd).Warn(fmt.Sprintf("The configuration did not load cleanly: %v", conn.LoadErr))
	}

	conn.Controls.ResolveAhead(cmd.Context())

	world := webWorld(cmd, conn, flags.DryRun)
	serve := serveAt(WebAt{
		Addr: webserver.LoopbackAddr(flags.Port), Socket: flags.Socket, Dir: handOverDir(cmdkit.EnvironmentOf(cmd).Process),
	})

	return serve(cmd.Context(), world.Config, world.Deps, world.Info, cmd.ErrOrStderr())
}

// reachFrom wires dir as conn was wired, under ctx, for the web server's
// switch, and moves the process there only once the server can serve it: its
// keys are ones the interface accepts and its configuration loaded cleanly.
func reachFrom(
	ctx context.Context, cmd *cobra.Command, conn cmdkit.Connection, dir string, dryRun bool,
) (webserver.World, error) {
	wired, err := wireAt(ctx, cmd, conn, dir)
	if errors.Is(err, errKeysRefused) {
		return webserver.World{}, fmt.Errorf("%w: %w", webserver.ErrConfigurationRefused, err)
	}

	if err != nil {
		return webserver.World{}, err
	}

	// A configuration that did not load would leave the server on the
	// defaults there, posting and pushing with settings nobody chose.
	err = wired.UnreadConfiguration()
	if err != nil {
		return webserver.World{}, fmt.Errorf("%w: %w", webserver.ErrConfigurationUnreadable, err)
	}

	wired.Controls.ResolveAhead(ctx)

	err = moveTo(cmd, dir)
	if err != nil {
		return webserver.World{}, err
	}

	return webWorld(cmd, wired, dryRun), nil
}

// webWorld is the web server's view of the directory conn is wired to.
func webWorld(cmd *cobra.Command, conn cmdkit.Connection, dryRun bool) webserver.World {
	info := webserver.Info{
		Version: buildinfo.Current(), DryRun: dryRun, ForgeKind: conn.Deps.Forge.Kind,
		Taskwarrior: conn.Config.Taskwarrior, Repository: conn.Where.Name(),
	}

	deps := WebDeps(conn.Deps)
	deps.UseForgeSettings = conn.Controls.UseForgeSettings
	deps.UseMessagingSettings = conn.Controls.UseMessagingSettings
	deps.PlaceSlackCredentials = conn.Controls.PlaceSlackCredentials
	deps.KeepSecrets = conn.Controls.KeepSecrets
	deps.RemoteHost = conn.Controls.RemoteHost
	deps.SaveLocks = conn.Controls.SaveLocks
	deps.Reach = func(ctx context.Context, dir string) (webserver.World, error) {
		return reachFrom(ctx, cmd, conn, dir, dryRun)
	}

	return webserver.World{Deps: deps, Config: conn.Config, Info: info}
}

// dir is the directory Dir names, or, with none, a directory that is never
// there.
func (at WebAt) dir() func() (string, error) {
	if at.Dir == nil {
		return func() (string, error) { return "", handover.ErrNoDir }
	}

	return at.Dir
}

// handOverDir is the directory env hands agent sessions over in, as
// handover.Dir names it from env's home and variables, a variable set empty
// as none.
func handOverDir(env wiring.Environment) func() (string, error) {
	return func() (string, error) {
		return handover.Dir(runtime.GOOS, env.Home, func(name string) (string, bool) {
			value := env.Getenv(name)

			return value, value != ""
		})
	}
}
