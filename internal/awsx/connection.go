package awsx

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/sts"

	"github.com/akyrey/plumb/internal/config"
	"github.com/akyrey/plumb/internal/keychain"
)

// ErrNotConfigured is returned while no AWS connection is set up.
var ErrNotConfigured = errors.New("no AWS session is set up: add one from the ☁ menu in the header (SSO start URL and region)")

// Settings describe where plumb signs in and which region it reads logs from.
type Settings struct {
	SSO config.SSO `json:"sso"`
	// Region is the region of the log groups. Empty means SSO.Region.
	Region string `json:"region,omitempty"`
}

// IsEmpty reports whether no setting is given.
func (s Settings) IsEmpty() bool { return s.SSO.IsEmpty() && s.Region == "" }

// LogsRegion is the region the CloudWatch Logs clients use.
func (s Settings) LogsRegion() string {
	if s.Region != "" {
		return s.Region
	}
	return s.SSO.Region
}

// Validate checks that the settings are complete and well formed.
func (s Settings) Validate() error {
	var errs []error
	if err := config.ValidateSSO(s.SSO); err != nil {
		errs = append(errs, err)
	}
	if s.Region != "" && !config.ValidRegion(s.Region) {
		errs = append(errs, fmt.Errorf("region %q must be an AWS region, e.g. eu-west-1", s.Region))
	}
	return errors.Join(errs...)
}

// TeamSettings are the settings the team config gives, with regionFlag
// (--region) taking precedence over its region.
func TeamSettings(cfg *config.Config, regionFlag string) Settings {
	region := regionFlag
	if region == "" {
		region = cfg.Region
	}
	return Settings{SSO: cfg.SSO, Region: region}
}

// Connection is the AWS backend plumb talks to. Its Settings can be changed
// while plumb runs: every call goes to the clients of the current Settings.
// It implements the CloudWatch Logs and STS subsets plumb uses, and sign-in.
type Connection struct {
	newSession func(config.SSO) *Session

	mu       sync.RWMutex
	settings Settings
	session  *Session
	clients  *Clients
}

// NewConnection returns an unconfigured Connection whose SSO tokens are kept
// in store.
func NewConnection(store keychain.Store) *Connection {
	return &Connection{newSession: func(s config.SSO) *Session { return NewSession(s, store) }}
}

// Configure validates s and switches every later call to it. A sign-in
// waiting for approval under the previous settings is cancelled; its stored
// tokens stay in the keychain, so switching back needs no new sign-in.
func (c *Connection) Configure(s Settings) error {
	if err := s.Validate(); err != nil {
		return err
	}
	session := c.newSession(s.SSO)
	clients, err := New(Options{Region: s.LogsRegion(), Credentials: session.Credentials()})
	if err != nil {
		return err
	}
	c.mu.Lock()
	prev := c.session
	c.settings, c.session, c.clients = s, session, clients
	c.mu.Unlock()
	if prev != nil {
		prev.cancelFlow()
	}
	return nil
}

// Reset forgets the settings: calls fail with ErrNotConfigured until the
// next Configure.
func (c *Connection) Reset() {
	c.mu.Lock()
	prev := c.session
	c.settings, c.session, c.clients = Settings{}, nil, nil
	c.mu.Unlock()
	if prev != nil {
		prev.cancelFlow()
	}
}

// Settings returns the current settings (empty when not configured).
func (c *Connection) Settings() Settings {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.settings
}

// Region returns the region of the log groups, or "" when not configured.
func (c *Connection) Region() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.clients == nil {
		return ""
	}
	return c.clients.Region
}

func (c *Connection) current() (*Session, *Clients, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.session == nil {
		return nil, nil, ErrNotConfigured
	}
	return c.session, c.clients, nil
}

// DescribeLogGroups implements catalog.Lister.
func (c *Connection) DescribeLogGroups(ctx context.Context, in *cloudwatchlogs.DescribeLogGroupsInput, optFns ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.DescribeLogGroupsOutput, error) {
	_, cl, err := c.current()
	if err != nil {
		return nil, err
	}
	return cl.Logs.DescribeLogGroups(ctx, in, optFns...)
}

// StartQuery implements insights.API.
func (c *Connection) StartQuery(ctx context.Context, in *cloudwatchlogs.StartQueryInput, optFns ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.StartQueryOutput, error) {
	_, cl, err := c.current()
	if err != nil {
		return nil, err
	}
	return cl.Logs.StartQuery(ctx, in, optFns...)
}

// GetQueryResults implements insights.API.
func (c *Connection) GetQueryResults(ctx context.Context, in *cloudwatchlogs.GetQueryResultsInput, optFns ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.GetQueryResultsOutput, error) {
	_, cl, err := c.current()
	if err != nil {
		return nil, err
	}
	return cl.Logs.GetQueryResults(ctx, in, optFns...)
}

// StopQuery implements insights.API.
func (c *Connection) StopQuery(ctx context.Context, in *cloudwatchlogs.StopQueryInput, optFns ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.StopQueryOutput, error) {
	_, cl, err := c.current()
	if err != nil {
		return nil, err
	}
	return cl.Logs.StopQuery(ctx, in, optFns...)
}

// StartLiveTail implements livetail.API.
func (c *Connection) StartLiveTail(ctx context.Context, in *cloudwatchlogs.StartLiveTailInput, optFns ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.StartLiveTailOutput, error) {
	_, cl, err := c.current()
	if err != nil {
		return nil, err
	}
	return cl.Logs.StartLiveTail(ctx, in, optFns...)
}

// GetCallerIdentity implements IdentityGetter.
func (c *Connection) GetCallerIdentity(ctx context.Context, in *sts.GetCallerIdentityInput, optFns ...func(*sts.Options)) (*sts.GetCallerIdentityOutput, error) {
	_, cl, err := c.current()
	if err != nil {
		return nil, err
	}
	return cl.STS.GetCallerIdentity(ctx, in, optFns...)
}

// BeginLogin starts an SSO sign-in with the current settings.
func (c *Connection) BeginLogin(ctx context.Context) (LoginStatus, error) {
	s, _, err := c.current()
	if err != nil {
		return LoginStatus{}, err
	}
	return s.BeginLogin(ctx)
}

// Accounts lists the accounts the signed-in user can open.
func (c *Connection) Accounts(ctx context.Context) ([]Account, error) {
	s, _, err := c.current()
	if err != nil {
		return nil, err
	}
	return s.Accounts(ctx)
}

// AccountRoles lists the roles the signed-in user can assume in accountID.
func (c *Connection) AccountRoles(ctx context.Context, accountID string) ([]string, error) {
	s, _, err := c.current()
	if err != nil {
		return nil, err
	}
	return s.AccountRoles(ctx, accountID)
}

// LoginStatus reports the sign-in started with BeginLogin.
func (c *Connection) LoginStatus() LoginStatus {
	s, _, err := c.current()
	if err != nil {
		return LoginStatus{State: LoginIdle}
	}
	return s.LoginStatus()
}

// Logout signs out of the current SSO session.
func (c *Connection) Logout(ctx context.Context) error {
	s, _, err := c.current()
	if err != nil {
		return err
	}
	return s.Logout(ctx)
}
