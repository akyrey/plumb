package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/akyrey/plumb/internal/awsx"
	"github.com/akyrey/plumb/internal/keychain"
	"github.com/akyrey/plumb/internal/personal"
)

var errNoSSO = errors.New("no AWS settings: add an AWS session in the web UI (plumb serve, the ☁ menu in the header), or add an sso section to plumb.yaml (see examples/team-config)")

// sessionFromFlags returns the AWS SSO session of the active named session
// (picked in the UI), otherwise of the sso section of plumb.yaml.
func sessionFromFlags(ctx context.Context, name string, args []string, noOpen *bool) (*awsx.Session, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	dir := fs.String("config", "", "team config directory (default $PLUMB_CONFIG, else the source chosen in the UI)")
	db := fs.String("db", "", "personal SQLite file (default ~/.config/plumb/plumb.db)")
	if noOpen != nil {
		fs.BoolVar(noOpen, "no-open", false, "print the sign-in URL without opening the browser")
	}
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if _, ok, err := openPinned(*dir); ok && err != nil {
		return nil, err
	}
	dbPath, err := storePath(*db)
	if err != nil {
		return nil, err
	}
	store, err := personal.Open(ctx, dbPath)
	if err != nil {
		return nil, err
	}
	defer store.Close()
	// No pull: signing in needs only the sso section, as last fetched.
	team, err := openTeamConfig(ctx, newSourceManager(store, dbPath), *dir, "", false)
	if err != nil {
		return nil, err
	}
	cfg := team.cfg
	sessions, err := awsx.LoadSessions(ctx, store)
	if err != nil {
		return nil, err
	}
	active, ok := sessions.ActiveSession(awsx.TeamSettings(cfg, ""))
	if !ok {
		return nil, errNoSSO
	}
	return awsx.NewSession(active.Settings.SSO, keychain.System{Service: awsx.KeychainService}), nil
}

// login signs in to AWS SSO from the terminal.
func login(args []string, stdout io.Writer) error {
	var noOpen bool
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	session, err := sessionFromFlags(ctx, "login", args, &noOpen)
	if err != nil {
		return err
	}

	l, err := session.StartLogin(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Signing in to AWS SSO as %s.\n\nOpen this page and approve the request:\n  %s\n\nCheck that it shows the code: %s\n\nWaiting for approval (Ctrl+C to cancel)…\n",
		session.Role(), l.VerificationURL, l.UserCode)
	if !noOpen {
		openBrowser(l.VerificationURL)
	}
	if err := session.FinishLogin(ctx, l); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Signed in. The session is stored in your keychain (service %q).\n", awsx.KeychainService)
	if !session.HasRole() {
		fmt.Fprintln(stdout, "No account and role are set for this session yet: choose them in the web UI (plumb serve).")
	}
	return nil
}

// logout ends the AWS SSO session and removes its tokens from the keychain.
func logout(args []string, stdout io.Writer) error {
	session, err := sessionFromFlags(context.Background(), "logout", args, nil)
	if err != nil {
		return err
	}
	if err := session.Logout(context.Background()); err != nil {
		return fmt.Errorf("sign out: %w", err)
	}
	fmt.Fprintln(stdout, "Signed out of AWS SSO.")
	return nil
}
