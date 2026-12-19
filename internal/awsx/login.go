package awsx

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ssooidc"
	oidctypes "github.com/aws/aws-sdk-go-v2/service/ssooidc/types"
)

// Sign-in uses the OAuth device authorization grant (RFC 8628): plumb shows a
// URL and a code, the user approves it in the browser, plumb polls for the
// token.
const (
	oidcClientName      = "plumb"
	oidcClientType      = "public"
	ssoScope            = "sso:account:access" // also makes Identity Center issue a refresh token
	grantDeviceCode     = "urn:ietf:params:oauth:grant-type:device_code"
	defaultPollInterval = 5 * time.Second
	slowDownStep        = 5 * time.Second
)

var (
	errLoginExpired = errors.New("the sign-in request expired before it was approved: start again")
	errLoginDenied  = errors.New("the sign-in request was denied in the browser")
)

// DeviceLogin is a sign-in waiting for the user to approve it in the browser.
type DeviceLogin struct {
	UserCode        string
	VerificationURL string
	ExpiresAt       time.Time

	client     ssoClient
	deviceCode string
	expiresIn  time.Duration
	interval   time.Duration
}

// StartLogin registers plumb with Identity Center and starts a device
// authorization. Show VerificationURL and UserCode to the user, then call
// FinishLogin.
func (s *Session) StartLogin(ctx context.Context) (*DeviceLogin, error) {
	reg, err := s.oidc.RegisterClient(ctx, &ssooidc.RegisterClientInput{
		ClientName: aws.String(oidcClientName),
		ClientType: aws.String(oidcClientType),
		Scopes:     []string{ssoScope},
	})
	if err != nil {
		return nil, fmt.Errorf("register plumb with AWS SSO in %s: %w", s.cfg.Region, err)
	}
	client := ssoClient{
		ID:        aws.ToString(reg.ClientId),
		Secret:    aws.ToString(reg.ClientSecret),
		ExpiresAt: time.Unix(reg.ClientSecretExpiresAt, 0),
	}
	auth, err := s.oidc.StartDeviceAuthorization(ctx, &ssooidc.StartDeviceAuthorizationInput{
		ClientId:     aws.String(client.ID),
		ClientSecret: aws.String(client.Secret),
		StartUrl:     aws.String(s.cfg.StartURL),
	})
	if err != nil {
		return nil, fmt.Errorf("start AWS SSO sign-in at %s: %w", s.cfg.StartURL, err)
	}
	url := aws.ToString(auth.VerificationUriComplete)
	if url == "" {
		url = aws.ToString(auth.VerificationUri)
	}
	interval := time.Duration(auth.Interval) * time.Second
	if interval <= 0 {
		interval = defaultPollInterval
	}
	expiresIn := time.Duration(auth.ExpiresIn) * time.Second
	return &DeviceLogin{
		UserCode:        aws.ToString(auth.UserCode),
		VerificationURL: url,
		ExpiresAt:       s.now().Add(expiresIn),
		client:          client,
		deviceCode:      aws.ToString(auth.DeviceCode),
		expiresIn:       expiresIn,
		interval:        interval,
	}, nil
}

// FinishLogin waits until the user approves the sign-in, then stores the
// tokens in the keychain.
func (s *Session) FinishLogin(ctx context.Context, l *DeviceLogin) error {
	ctx, cancel := context.WithTimeout(ctx, l.expiresIn)
	defer cancel()
	interval := l.interval
	for {
		if err := s.sleep(ctx, interval); err != nil {
			return loginWaitError(err)
		}
		out, err := s.oidc.CreateToken(ctx, &ssooidc.CreateTokenInput{
			ClientId:     aws.String(l.client.ID),
			ClientSecret: aws.String(l.client.Secret),
			GrantType:    aws.String(grantDeviceCode),
			DeviceCode:   aws.String(l.deviceCode),
		})
		var (
			pending *oidctypes.AuthorizationPendingException
			slow    *oidctypes.SlowDownException
			denied  *oidctypes.AccessDeniedException
			expired *oidctypes.ExpiredTokenException
		)
		switch {
		case errors.As(err, &pending):
			continue
		case errors.As(err, &slow):
			interval += slowDownStep
			continue
		case errors.As(err, &denied):
			return errLoginDenied
		case errors.As(err, &expired):
			return errLoginExpired
		case err != nil:
			return fmt.Errorf("finish AWS SSO sign-in: %w", loginWaitError(err))
		}
		return s.saveLogin(l.client, out)
	}
}

func loginWaitError(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return errLoginExpired
	}
	return err
}

// LoginState is where a sign-in started from the UI stands.
type LoginState string

// Sign-in states reported to the UI.
const (
	LoginIdle     LoginState = "idle"
	LoginPending  LoginState = "pending"
	LoginSignedIn LoginState = "signed_in"
	LoginFailed   LoginState = "failed"
)

// LoginStatus reports a sign-in started with BeginLogin.
type LoginStatus struct {
	State           LoginState `json:"state"`
	UserCode        string     `json:"userCode,omitempty"`
	VerificationURL string     `json:"verificationUrl,omitempty"`
	ExpiresAt       *time.Time `json:"expiresAt,omitempty"`
	Error           string     `json:"error,omitempty"`
}

type loginFlow struct {
	status LoginStatus
	cancel context.CancelFunc
}

// BeginLogin starts a sign-in and waits for its approval in the background,
// replacing any sign-in already in progress. Poll LoginStatus for the outcome.
func (s *Session) BeginLogin(ctx context.Context) (LoginStatus, error) {
	l, err := s.StartLogin(ctx)
	if err != nil {
		return LoginStatus{}, err
	}
	// The wait outlives the HTTP request that started it.
	waitCtx, cancel := context.WithCancel(context.Background())
	flow := &loginFlow{
		status: LoginStatus{State: LoginPending, UserCode: l.UserCode, VerificationURL: l.VerificationURL, ExpiresAt: &l.ExpiresAt},
		cancel: cancel,
	}
	s.flowMu.Lock()
	prev := s.flow
	s.flow = flow
	s.flowMu.Unlock()
	if prev != nil {
		prev.cancel()
	}
	// Taken before the wait starts: endFlow overwrites flow.status (under
	// flowMu) as soon as the wait ends, and the caller needs the user code.
	started := flow.status
	go func() {
		s.endFlow(flow, s.FinishLogin(waitCtx, l))
	}()
	return started, nil
}

// endFlow records the outcome, unless the flow was replaced or cancelled.
func (s *Session) endFlow(flow *loginFlow, err error) {
	defer flow.cancel()
	s.flowMu.Lock()
	defer s.flowMu.Unlock()
	if s.flow != flow {
		return
	}
	if err != nil {
		flow.status = LoginStatus{State: LoginFailed, Error: err.Error()}
		return
	}
	flow.status = LoginStatus{State: LoginSignedIn}
}

// LoginStatus returns the state of the latest sign-in started with BeginLogin.
func (s *Session) LoginStatus() LoginStatus {
	s.flowMu.Lock()
	defer s.flowMu.Unlock()
	if s.flow == nil {
		return LoginStatus{State: LoginIdle}
	}
	return s.flow.status
}

func (s *Session) cancelFlow() {
	s.flowMu.Lock()
	flow := s.flow
	s.flow = nil
	s.flowMu.Unlock()
	if flow != nil {
		flow.cancel()
	}
}
