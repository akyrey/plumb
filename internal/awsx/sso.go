package awsx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sso"
	"github.com/aws/aws-sdk-go-v2/service/ssooidc"
	oidctypes "github.com/aws/aws-sdk-go-v2/service/ssooidc/types"

	"github.com/akyrey/plumb/internal/config"
	"github.com/akyrey/plumb/internal/keychain"
)

// KeychainService is the keychain service plumb files its items under.
const KeychainService = "plumb"

const (
	// tokenRefreshWindow refreshes the SSO access token this long before it expires.
	tokenRefreshWindow = 5 * time.Minute
	grantRefreshToken  = "refresh_token"
	credentialSource   = "plumb-sso"

	// Keychain items, one per secret: `security -i` cannot store long lines,
	// so the tokens are not bundled into a single item.
	itemClient  = "client"
	itemAccess  = "access"
	itemRefresh = "refresh"
)

var (
	errNotSignedIn    = fmt.Errorf("%w: not signed in to AWS SSO", ErrCredentials)
	errSessionExpired = fmt.Errorf("%w: the AWS SSO session has expired", ErrCredentials)
)

// OIDCAPI is the subset of the IAM Identity Center OIDC client plumb uses.
type OIDCAPI interface {
	RegisterClient(ctx context.Context, in *ssooidc.RegisterClientInput, optFns ...func(*ssooidc.Options)) (*ssooidc.RegisterClientOutput, error)
	StartDeviceAuthorization(ctx context.Context, in *ssooidc.StartDeviceAuthorizationInput, optFns ...func(*ssooidc.Options)) (*ssooidc.StartDeviceAuthorizationOutput, error)
	CreateToken(ctx context.Context, in *ssooidc.CreateTokenInput, optFns ...func(*ssooidc.Options)) (*ssooidc.CreateTokenOutput, error)
}

// PortalAPI is the subset of the AWS access portal client plumb uses.
type PortalAPI interface {
	GetRoleCredentials(ctx context.Context, in *sso.GetRoleCredentialsInput, optFns ...func(*sso.Options)) (*sso.GetRoleCredentialsOutput, error)
	ListAccounts(ctx context.Context, in *sso.ListAccountsInput, optFns ...func(*sso.Options)) (*sso.ListAccountsOutput, error)
	ListAccountRoles(ctx context.Context, in *sso.ListAccountRolesInput, optFns ...func(*sso.Options)) (*sso.ListAccountRolesOutput, error)
	Logout(ctx context.Context, in *sso.LogoutInput, optFns ...func(*sso.Options)) (*sso.LogoutOutput, error)
}

// ssoClient is plumb's registration with Identity Center. Its secret is
// needed to refresh tokens, so it is kept in the keychain too.
type ssoClient struct {
	ID        string    `json:"id"`
	Secret    string    `json:"secret"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type ssoAccess struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// ssoTokens is everything a signed-in Session keeps in the keychain.
type ssoTokens struct {
	Client  ssoClient
	Access  ssoAccess
	Refresh string
}

// Session signs in to IAM Identity Center and hands out short-lived role
// credentials for one account and role. SSO tokens are kept in the keychain
// so a sign-in survives restarts; role credentials stay in memory.
type Session struct {
	cfg    config.SSO
	oidc   OIDCAPI
	portal PortalAPI
	store  keychain.Store
	now    func() time.Time
	sleep  func(context.Context, time.Duration) error
	creds  *aws.CredentialsCache

	mu     sync.Mutex
	loaded bool
	tok    *ssoTokens // nil when signed out

	flowMu sync.Mutex
	flow   *loginFlow
}

// NewSession returns a Session backed by the real Identity Center APIs. The
// clients are unauthenticated: these APIs take tokens, not AWS credentials.
func NewSession(cfg config.SSO, store keychain.Store) *Session {
	base := aws.Config{Region: cfg.Region, Credentials: aws.AnonymousCredentials{}}
	return newSession(cfg, ssooidc.NewFromConfig(base), sso.NewFromConfig(base), store)
}

func newSession(cfg config.SSO, oidc OIDCAPI, portal PortalAPI, store keychain.Store) *Session {
	s := &Session{cfg: cfg, oidc: oidc, portal: portal, store: store, now: time.Now, sleep: sleepCtx}
	s.creds = aws.NewCredentialsCache(aws.CredentialsProviderFunc(s.retrieve))
	return s
}

// Credentials returns a cached provider of role credentials for the
// configured account and role.
func (s *Session) Credentials() aws.CredentialsProvider { return s.creds }

// Role describes the account and role the Session signs in to.
func (s *Session) Role() string {
	if !s.cfg.HasRole() {
		return "an account and role chosen after signing in"
	}
	return fmt.Sprintf("%s in account %s", s.cfg.RoleName, s.cfg.AccountID)
}

// HasRole reports whether the Session's account and role are set.
func (s *Session) HasRole() bool { return s.cfg.HasRole() }

func (s *Session) retrieve(ctx context.Context) (aws.Credentials, error) {
	// Signing in comes first: only then can the account and role be listed.
	token, err := s.accessToken(ctx)
	if err != nil {
		return aws.Credentials{}, err
	}
	if !s.cfg.HasRole() {
		return aws.Credentials{}, ErrRoleNotChosen
	}
	out, err := s.portal.GetRoleCredentials(ctx, &sso.GetRoleCredentialsInput{
		AccessToken: aws.String(token),
		AccountId:   aws.String(s.cfg.AccountID),
		RoleName:    aws.String(s.cfg.RoleName),
	})
	if err != nil {
		// Signs out when the token was revoked or the session ended upstream.
		return aws.Credentials{}, s.portalError("get role credentials for "+s.Role(), err)
	}
	rc := out.RoleCredentials
	if rc == nil {
		return aws.Credentials{}, fmt.Errorf("get role credentials for %s: empty response", s.Role())
	}
	return aws.Credentials{
		AccessKeyID:     aws.ToString(rc.AccessKeyId),
		SecretAccessKey: aws.ToString(rc.SecretAccessKey),
		SessionToken:    aws.ToString(rc.SessionToken),
		Source:          credentialSource,
		CanExpire:       true,
		Expires:         time.UnixMilli(rc.Expiration),
	}, nil
}

// accessToken returns a valid SSO access token, refreshing it when it is
// about to expire.
func (s *Session) accessToken(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.loadLocked(); err != nil {
		return "", err
	}
	if s.tok == nil {
		return "", errNotSignedIn
	}
	if s.now().Add(tokenRefreshWindow).Before(s.tok.Access.ExpiresAt) {
		return s.tok.Access.Token, nil
	}
	if err := s.refreshLocked(ctx); err != nil {
		return "", err
	}
	return s.tok.Access.Token, nil
}

// refreshLocked replaces the access token using the refresh token. If
// refreshing fails for a transient reason the old token is kept while it is
// still valid.
func (s *Session) refreshLocked(ctx context.Context) error {
	cur := s.tok
	stillValid := s.now().Before(cur.Access.ExpiresAt)
	if cur.Refresh == "" || !s.now().Before(cur.Client.ExpiresAt) {
		if stillValid {
			return nil
		}
		return errSessionExpired
	}
	out, err := s.oidc.CreateToken(ctx, &ssooidc.CreateTokenInput{
		ClientId:     aws.String(cur.Client.ID),
		ClientSecret: aws.String(cur.Client.Secret),
		GrantType:    aws.String(grantRefreshToken),
		RefreshToken: aws.String(cur.Refresh),
	})
	if isSessionOver(err) {
		s.forgetLocked()
		return errSessionExpired
	}
	if err != nil {
		if stillValid {
			slog.Warn("could not refresh AWS SSO token, using the current one", "err", err)
			return nil
		}
		return fmt.Errorf("refresh AWS SSO token: %w", err)
	}
	next := &ssoTokens{
		Client:  cur.Client,
		Access:  ssoAccess{Token: aws.ToString(out.AccessToken), ExpiresAt: s.now().Add(time.Duration(out.ExpiresIn) * time.Second)},
		Refresh: cur.Refresh,
	}
	if out.RefreshToken != nil {
		next.Refresh = aws.ToString(out.RefreshToken)
	}
	if err := s.writeTokens(next); err != nil {
		return err
	}
	s.tok = next
	return nil
}

// isSessionOver reports whether a token error means signing in again is the
// only way forward.
func isSessionOver(err error) bool {
	var (
		grant   *oidctypes.InvalidGrantException
		expired *oidctypes.ExpiredTokenException
		client  *oidctypes.InvalidClientException
		unauth  *oidctypes.UnauthorizedClientException
		denied  *oidctypes.AccessDeniedException
	)
	return errors.As(err, &grant) || errors.As(err, &expired) || errors.As(err, &client) ||
		errors.As(err, &unauth) || errors.As(err, &denied)
}

// saveLogin stores freshly issued tokens and makes them current.
func (s *Session) saveLogin(client ssoClient, out *ssooidc.CreateTokenOutput) error {
	tok := &ssoTokens{
		Client:  client,
		Access:  ssoAccess{Token: aws.ToString(out.AccessToken), ExpiresAt: s.now().Add(time.Duration(out.ExpiresIn) * time.Second)},
		Refresh: aws.ToString(out.RefreshToken),
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.writeTokens(tok); err != nil {
		return err
	}
	s.tok, s.loaded = tok, true
	s.creds.Invalidate()
	return nil
}

// Logout ends the SSO session upstream (best effort), removes the tokens
// from the keychain and drops cached role credentials.
func (s *Session) Logout(ctx context.Context) error {
	s.cancelFlow()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.loadLocked(); err != nil {
		slog.Warn("could not read AWS SSO tokens before signing out", "err", err)
	}
	if s.tok != nil {
		if _, err := s.portal.Logout(ctx, &sso.LogoutInput{AccessToken: aws.String(s.tok.Access.Token)}); err != nil {
			slog.Warn("AWS SSO sign-out failed upstream; local tokens are removed anyway", "err", err)
		}
	}
	return s.forgetLocked()
}

func (s *Session) forget() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.forgetLocked(); err != nil {
		slog.Warn("could not remove AWS SSO tokens from the keychain", "err", err)
	}
}

func (s *Session) forgetLocked() error {
	s.tok, s.loaded = nil, true
	s.creds.Invalidate()
	return s.deleteTokens()
}

// loadLocked reads the tokens from the keychain once.
func (s *Session) loadLocked() error {
	if s.loaded {
		return nil
	}
	tok, err := s.readTokens()
	if errors.Is(err, keychain.ErrNotFound) {
		s.tok, s.loaded = nil, true
		return nil
	}
	if err != nil {
		return err
	}
	s.tok, s.loaded = tok, true
	return nil
}

func (s *Session) key(item string) string { return s.cfg.StartURL + "#" + item }

func (s *Session) readTokens() (*ssoTokens, error) {
	var tok ssoTokens
	if err := s.readJSON(itemClient, &tok.Client); err != nil {
		return nil, err
	}
	if err := s.readJSON(itemAccess, &tok.Access); err != nil {
		return nil, err
	}
	refresh, err := s.store.Get(s.key(itemRefresh))
	if err != nil && !errors.Is(err, keychain.ErrNotFound) {
		return nil, err
	}
	tok.Refresh = refresh
	return &tok, nil
}

func (s *Session) readJSON(item string, v any) error {
	raw, err := s.store.Get(s.key(item))
	if err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(raw), v); err != nil {
		return fmt.Errorf("keychain item %s is corrupt (sign in again): %w", s.key(item), err)
	}
	return nil
}

func (s *Session) writeTokens(tok *ssoTokens) error {
	for item, v := range map[string]any{itemClient: tok.Client, itemAccess: tok.Access} {
		raw, err := json.Marshal(v)
		if err != nil {
			return fmt.Errorf("encode %s: %w", item, err)
		}
		if err := s.store.Set(s.key(item), string(raw)); err != nil {
			return err
		}
	}
	if tok.Refresh == "" {
		return ignoreNotFound(s.store.Delete(s.key(itemRefresh)))
	}
	return s.store.Set(s.key(itemRefresh), tok.Refresh)
}

func (s *Session) deleteTokens() error {
	var errs []error
	for _, item := range []string{itemClient, itemAccess, itemRefresh} {
		errs = append(errs, ignoreNotFound(s.store.Delete(s.key(item))))
	}
	return errors.Join(errs...)
}

func ignoreNotFound(err error) error {
	if errors.Is(err, keychain.ErrNotFound) {
		return nil
	}
	return err
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
