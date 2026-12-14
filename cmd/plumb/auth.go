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
	"github.com/akyrey/plumb/internal/config"
	"github.com/akyrey/plumb/internal/keychain"
)

var errNoSSO = errors.New("plumb.yaml has no sso section: add sso.startUrl, sso.region, sso.accountId and sso.roleName (see examples/team-config), or use --demo")

// ssoSession returns the AWS SSO session described by the team config, with
// its tokens kept in the OS keychain.
func ssoSession(cfg *config.Config) (*awsx.Session, error) {
	if cfg.SSO.IsEmpty() {
		return nil, errNoSSO
	}
	return awsx.NewSession(cfg.SSO, keychain.System{Service: awsx.KeychainService}), nil
}

func sessionFromFlags(name string, args []string, noOpen *bool) (*awsx.Session, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	dir := fs.String("config", "", "team config directory (default $PLUMB_CONFIG or .)")
	if noOpen != nil {
		fs.BoolVar(noOpen, "no-open", false, "print the sign-in URL without opening the browser")
	}
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	cfg, err := config.Load(configDir(*dir))
	if err != nil {
		return nil, err
	}
	return ssoSession(cfg)
}

// login signs in to AWS SSO from the terminal.
func login(args []string, stdout io.Writer) error {
	var noOpen bool
	session, err := sessionFromFlags("login", args, &noOpen)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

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
	return nil
}

// logout ends the AWS SSO session and removes its tokens from the keychain.
func logout(args []string, stdout io.Writer) error {
	session, err := sessionFromFlags("logout", args, nil)
	if err != nil {
		return err
	}
	if err := session.Logout(context.Background()); err != nil {
		return fmt.Errorf("sign out: %w", err)
	}
	fmt.Fprintln(stdout, "Signed out of AWS SSO.")
	return nil
}
