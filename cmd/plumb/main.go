// Command plumb is a local web UI for drilling into CloudWatch Logs
// Insights. Run `plumb serve` and set up the team config from the UI.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/akyrey/plumb/internal/awsx"
	"github.com/akyrey/plumb/internal/config"
	"github.com/akyrey/plumb/internal/demo"
	"github.com/akyrey/plumb/internal/httpapi"
	"github.com/akyrey/plumb/internal/keychain"
	"github.com/akyrey/plumb/internal/livetail"
	"github.com/akyrey/plumb/internal/personal"
	"github.com/akyrey/plumb/web"
)

// Set by the release build (-ldflags "-X main.version=...").
var version = "dev"

const (
	defaultPort     = 7878
	configEnvVar    = "PLUMB_CONFIG"
	devTokenEnvVar  = "PLUMB_DEV_TOKEN" // fixed session token for `make dev`
	demoDays        = 8
	shutdownTimeout = 5 * time.Second
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "plumb:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	if desktopBuild && (len(args) == 0 || isDeepLinkArg(args[0])) {
		// Launched from Finder / the Dock, or by a plumb:// link on
		// Windows and Linux: there is no terminal to read.
		return desktop(nil)
	}
	if len(args) == 0 {
		usage(stderr)
		return errors.New("missing command")
	}
	switch args[0] {
	case "serve":
		return serve(args[1:], stdout)
	case "desktop":
		return desktop(args[1:])
	case "validate":
		return validate(args[1:], stdout)
	case "login":
		return login(args[1:], stdout)
	case "logout":
		return logout(args[1:], stdout)
	case "version", "--version", "-v":
		fmt.Fprintln(stdout, "plumb", version)
		return nil
	case "help", "-h", "--help":
		usage(stdout)
		return nil
	default:
		usage(stderr)
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func usage(w io.Writer) {
	fmt.Fprint(w, `plumb: drill into CloudWatch Logs Insights from a local web UI

Usage:
  plumb serve    [--config DIR] [--region R] [--port N] [--no-open] [--db FILE] [--demo]
  plumb login    [--config DIR] [--db FILE] [--no-open]
  plumb logout   [--config DIR] [--db FILE]
  plumb validate [--config DIR]
  plumb version

Without --config (or $PLUMB_CONFIG), plumb uses the team config chosen in
the web UI (Team config… > Source): its own copy of the example config, a
folder, or a git repository it keeps pulled (read-only). --config pins a
folder that contains plumb.yaml. validate checks --config, $PLUMB_CONFIG
or the current directory.

plumb signs in through AWS IAM Identity Center (SSO) and keeps its tokens in
the OS keychain. It never reads ~/.aws. The SSO settings come from the AWS
settings dialog of the web UI when you saved some there, otherwise from the
sso section of plumb.yaml. You can sign in from the web UI, or with
"plumb login" beforehand.
`)
}

func configDir(flagValue string) string {
	if flagValue != "" {
		return flagValue
	}
	if env := os.Getenv(configEnvVar); env != "" {
		return env
	}
	return "."
}

func validate(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	dir := fs.String("config", "", "team config directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := config.Load(configDir(*dir))
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "OK: %s (%d Log Sources, %d Canonical Fields, %d Saved Queries)\n",
		cfg.Dir, len(cfg.LogSources), len(cfg.CanonicalFields), len(cfg.Queries))
	return nil
}

type serveFlags struct {
	config, region, db string
	port               int
	noOpen, demo       bool
}

func parseServe(args []string) (serveFlags, error) {
	var f serveFlags
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.StringVar(&f.config, "config", "", "team config directory (default $PLUMB_CONFIG, else the source chosen in the UI)")
	fs.StringVar(&f.region, "region", "", "AWS region of the log groups (default: plumb.yaml region, then sso.region)")
	fs.StringVar(&f.db, "db", "", "personal SQLite file (default ~/.config/plumb/plumb.db)")
	fs.IntVar(&f.port, "port", defaultPort, "port to listen on (localhost only)")
	fs.BoolVar(&f.noOpen, "no-open", false, "do not open the browser")
	fs.BoolVar(&f.demo, "demo", false, "use built-in synthetic logs instead of AWS (no credentials needed)")
	return f, fs.Parse(args)
}

func serve(args []string, stdout io.Writer) error {
	f, err := parseServe(args)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv, closeStore, err := newServer(ctx, f, "", desktopHooks{})
	if err != nil {
		return err
	}
	defer closeStore()
	return listen(ctx, srv, f, stdout)
}

// desktopHooks are what the desktop app adds to the API server.
type desktopHooks struct {
	openURL   func(string) error
	saveFile  func(name string, content []byte) (bool, error)
	extraHead string
}

// newServer opens the personal store, loads the team config (see
// openTeamConfig; legacyDir is the desktop app's remembered folder) and
// builds the API server. shell is empty except in the desktop app. The
// returned func closes the store.
func newServer(ctx context.Context, f serveFlags, legacyDir string, shell desktopHooks) (*httpapi.Server, func(), error) {
	if _, ok, err := openPinned(f.config); ok && err != nil {
		return nil, nil, err
	}
	dbPath, err := storePath(f.db)
	if err != nil {
		return nil, nil, err
	}
	store, err := personal.Open(ctx, dbPath)
	if err != nil {
		return nil, nil, err
	}
	closeStore := func() {
		if err := store.Close(); err != nil {
			slog.Warn("close personal store", "err", err)
		}
	}
	sources := newSourceManager(store, dbPath)
	team, err := openTeamConfig(ctx, sources, f.config, legacyDir, true)
	if err != nil {
		closeStore()
		return nil, nil, err
	}
	deps, err := backend(ctx, f, team.cfg, store)
	if err != nil {
		closeStore()
		return nil, nil, err
	}

	deps.Source = team.prepared
	deps.SourceError = team.startErr
	deps.Sources = sources
	deps.Pinned = team.pinned
	deps.Store = store
	deps.UI = web.UI()
	deps.Token = os.Getenv(devTokenEnvVar)
	deps.OpenURL = shell.openURL
	deps.SaveFile = shell.saveFile
	deps.ExtraHead = shell.extraHead
	deps.Version = version
	srv, err := httpapi.New(deps)
	if err != nil {
		closeStore()
		return nil, nil, err
	}
	return srv, closeStore, nil
}

// backend returns the AWS-facing dependencies: real clients signed in
// through AWS SSO, or the in-memory demo backend with --demo. Without any
// AWS settings plumb still starts, and the UI asks for them.
func backend(ctx context.Context, f serveFlags, cfg *config.Config, store *personal.Store) (httpapi.Deps, error) {
	if f.demo {
		b := demo.NewBackend(time.Now(), demoDays)
		return httpapi.Deps{Logs: b, STS: b, Region: "demo", Tail: b}, nil
	}
	conn := awsx.NewConnection(keychain.System{Service: awsx.KeychainService})
	sessions, err := awsx.LoadSessions(ctx, store)
	if err != nil {
		return httpapi.Deps{}, err
	}
	if active, ok := sessions.ActiveSession(awsx.TeamSettings(cfg, f.region)); ok {
		if err := conn.Configure(active.Settings); err != nil {
			return httpapi.Deps{}, fmt.Errorf("AWS session %q: %w", active.Alias, err)
		}
	}
	return httpapi.Deps{
		Logs:       conn,
		STS:        conn,
		Tail:       livetail.SDKStarter{API: conn},
		Auth:       conn,
		Connection: conn,
		RegionFlag: f.region,
	}, nil
}

// storePath is the personal SQLite file: --db, else the default one.
func storePath(flagValue string) (string, error) {
	if flagValue != "" {
		return flagValue, nil
	}
	return personal.DefaultPath()
}

func listen(ctx context.Context, srv *httpapi.Server, f serveFlags, stdout io.Writer) error {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", f.port))
	if err != nil {
		return fmt.Errorf("listen on port %d: %w (is plumb already running? try --port)", f.port, err)
	}
	url := fmt.Sprintf("http://localhost:%d/", f.port)
	httpSrv := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	fmt.Fprintf(stdout, "plumb %s listening on %s (Ctrl+C to stop)\n", version, url)
	if !f.noOpen {
		openBrowser(url)
	}
	errCh := make(chan error, 1)
	go func() { errCh <- httpSrv.Serve(ln) }()
	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("shutdown: %w", err)
	}
	return nil
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "linux":
		cmd = exec.Command("xdg-open", url)
	default:
		return
	}
	if err := cmd.Start(); err != nil {
		slog.Warn("could not open browser", "err", err)
	}
}
