package awsx

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sso"
	ssotypes "github.com/aws/aws-sdk-go-v2/service/sso/types"
	"github.com/aws/aws-sdk-go-v2/service/ssooidc"
	oidctypes "github.com/aws/aws-sdk-go-v2/service/ssooidc/types"

	"github.com/akyrey/plumb/internal/config"
	"github.com/akyrey/plumb/internal/keychain"
)

var testSSO = config.SSO{
	StartURL:  "https://my-org.awsapps.com/start",
	Region:    "eu-west-1",
	AccountID: "123456789012",
	RoleName:  "ReadOnly",
}

var testNow = time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)

// fakeOIDC answers device-code polls from pollErrs in order, then succeeds.
type fakeOIDC struct {
	mu         sync.Mutex
	pollErrs   []error
	refreshErr error
	calls      []string
}

func (f *fakeOIDC) record(call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
}

func (f *fakeOIDC) RegisterClient(context.Context, *ssooidc.RegisterClientInput, ...func(*ssooidc.Options)) (*ssooidc.RegisterClientOutput, error) {
	f.record("register")
	return &ssooidc.RegisterClientOutput{
		ClientId: aws.String("cid"), ClientSecret: aws.String("csecret"),
		ClientSecretExpiresAt: testNow.Add(90 * 24 * time.Hour).Unix(),
	}, nil
}

func (f *fakeOIDC) StartDeviceAuthorization(_ context.Context, in *ssooidc.StartDeviceAuthorizationInput, _ ...func(*ssooidc.Options)) (*ssooidc.StartDeviceAuthorizationOutput, error) {
	f.record("start " + aws.ToString(in.StartUrl))
	return &ssooidc.StartDeviceAuthorizationOutput{
		DeviceCode: aws.String("dev"), UserCode: aws.String("ABCD-EFGH"),
		VerificationUri:         aws.String("https://device.sso.eu-west-1.amazonaws.com/"),
		VerificationUriComplete: aws.String("https://device.sso.eu-west-1.amazonaws.com/?user_code=ABCD-EFGH"),
		ExpiresIn:               600, Interval: 1,
	}, nil
}

func (f *fakeOIDC) CreateToken(_ context.Context, in *ssooidc.CreateTokenInput, _ ...func(*ssooidc.Options)) (*ssooidc.CreateTokenOutput, error) {
	grant := aws.ToString(in.GrantType)
	f.record("token " + grant)
	f.mu.Lock()
	defer f.mu.Unlock()
	if grant == grantRefreshToken {
		if f.refreshErr != nil {
			return nil, f.refreshErr
		}
		return &ssooidc.CreateTokenOutput{AccessToken: aws.String("access-2"), ExpiresIn: 3600, RefreshToken: aws.String("refresh-2")}, nil
	}
	if len(f.pollErrs) > 0 {
		err := f.pollErrs[0]
		f.pollErrs = f.pollErrs[1:]
		return nil, err
	}
	return &ssooidc.CreateTokenOutput{AccessToken: aws.String("access-1"), ExpiresIn: 3600, RefreshToken: aws.String("refresh-1")}, nil
}

type fakePortal struct {
	err       error
	gotToken  string
	loggedOut string
	logoutErr error
	// accounts are served two per page; roles per account id.
	accounts []ssotypes.AccountInfo
	roles    map[string][]string
	listErr  error
}

const fakePageSize = 2

func (f *fakePortal) ListAccounts(_ context.Context, in *sso.ListAccountsInput, _ ...func(*sso.Options)) (*sso.ListAccountsOutput, error) {
	f.gotToken = aws.ToString(in.AccessToken)
	if f.listErr != nil {
		return nil, f.listErr
	}
	start := 0
	if in.NextToken != nil {
		start = len(aws.ToString(in.NextToken))
	}
	end := min(start+fakePageSize, len(f.accounts))
	out := &sso.ListAccountsOutput{AccountList: f.accounts[start:end]}
	if end < len(f.accounts) {
		out.NextToken = aws.String(strings.Repeat("x", end))
	}
	return out, nil
}

func (f *fakePortal) ListAccountRoles(_ context.Context, in *sso.ListAccountRolesInput, _ ...func(*sso.Options)) (*sso.ListAccountRolesOutput, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	out := &sso.ListAccountRolesOutput{}
	for _, r := range f.roles[aws.ToString(in.AccountId)] {
		out.RoleList = append(out.RoleList, ssotypes.RoleInfo{RoleName: aws.String(r), AccountId: in.AccountId})
	}
	return out, nil
}

func (f *fakePortal) GetRoleCredentials(_ context.Context, in *sso.GetRoleCredentialsInput, _ ...func(*sso.Options)) (*sso.GetRoleCredentialsOutput, error) {
	f.gotToken = aws.ToString(in.AccessToken)
	if f.err != nil {
		return nil, f.err
	}
	return &sso.GetRoleCredentialsOutput{RoleCredentials: &ssotypes.RoleCredentials{
		AccessKeyId: aws.String("ASIA"), SecretAccessKey: aws.String("sk"), SessionToken: aws.String("st"),
		Expiration: testNow.Add(time.Hour).UnixMilli(),
	}}, nil
}

func (f *fakePortal) Logout(_ context.Context, in *sso.LogoutInput, _ ...func(*sso.Options)) (*sso.LogoutOutput, error) {
	f.loggedOut = aws.ToString(in.AccessToken)
	return &sso.LogoutOutput{}, f.logoutErr
}

type fixture struct {
	s      *Session
	oidc   *fakeOIDC
	portal *fakePortal
	store  *keychain.Memory
	now    time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{oidc: &fakeOIDC{}, portal: &fakePortal{}, store: keychain.NewMemory(), now: testNow}
	f.s = newSession(testSSO, f.oidc, f.portal, f.store)
	f.s.now = func() time.Time { return f.now }
	f.s.sleep = func(ctx context.Context, _ time.Duration) error { return ctx.Err() }
	return f
}

func (f *fixture) login(t *testing.T) {
	t.Helper()
	l, err := f.s.StartLogin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := f.s.FinishLogin(context.Background(), l); err != nil {
		t.Fatal(err)
	}
}

func TestRetrieveWithoutSignInIsCredentialsError(t *testing.T) {
	f := newFixture(t)
	_, err := f.s.Credentials().Retrieve(context.Background())
	if !errors.Is(err, ErrCredentials) {
		t.Fatalf("Retrieve = %v, want ErrCredentials", err)
	}
}

func TestLoginStoresTokensInKeychainAndYieldsRoleCredentials(t *testing.T) {
	f := newFixture(t)
	f.oidc.pollErrs = []error{&oidctypes.AuthorizationPendingException{}, &oidctypes.SlowDownException{}}

	l, err := f.s.StartLogin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if l.UserCode != "ABCD-EFGH" || !strings.Contains(l.VerificationURL, "user_code=ABCD-EFGH") {
		t.Fatalf("DeviceLogin = %+v", l)
	}
	if err := f.s.FinishLogin(context.Background(), l); err != nil {
		t.Fatal(err)
	}
	if f.store.Len() != 3 {
		t.Errorf("keychain holds %d items, want client, access and refresh", f.store.Len())
	}

	creds, err := f.s.Credentials().Retrieve(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if creds.AccessKeyID != "ASIA" || !creds.CanExpire || f.portal.gotToken != "access-1" {
		t.Errorf("creds = %+v, portal token %q", creds, f.portal.gotToken)
	}
}

func TestSignInSurvivesRestart(t *testing.T) {
	f := newFixture(t)
	f.login(t)

	restarted := newSession(testSSO, f.oidc, f.portal, f.store)
	restarted.now = f.s.now
	if _, err := restarted.Credentials().Retrieve(context.Background()); err != nil {
		t.Fatalf("Retrieve after restart = %v", err)
	}
}

func TestExpiringTokenIsRefreshed(t *testing.T) {
	f := newFixture(t)
	f.login(t)
	f.now = f.now.Add(58 * time.Minute) // inside the refresh window

	if _, err := f.s.Credentials().Retrieve(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.portal.gotToken != "access-2" {
		t.Errorf("portal got token %q, want refreshed access-2", f.portal.gotToken)
	}
	if v, _ := f.store.Get(testSSO.StartURL + "#refresh"); v != "refresh-2" {
		t.Errorf("stored refresh token = %q, want rotated refresh-2", v)
	}
}

func TestRejectedRefreshSignsOut(t *testing.T) {
	f := newFixture(t)
	f.login(t)
	f.oidc.refreshErr = &oidctypes.InvalidGrantException{}
	f.now = f.now.Add(2 * time.Hour)

	_, err := f.s.Credentials().Retrieve(context.Background())
	if !errors.Is(err, ErrCredentials) {
		t.Fatalf("Retrieve = %v, want ErrCredentials", err)
	}
	if f.store.Len() != 0 {
		t.Errorf("keychain still holds %d items", f.store.Len())
	}
}

func TestTransientRefreshFailureKeepsValidToken(t *testing.T) {
	f := newFixture(t)
	f.login(t)
	f.oidc.refreshErr = errors.New("network down")
	f.now = f.now.Add(58 * time.Minute)

	if _, err := f.s.Credentials().Retrieve(context.Background()); err != nil {
		t.Fatalf("Retrieve = %v", err)
	}
	if f.portal.gotToken != "access-1" {
		t.Errorf("portal got %q, want the still-valid access-1", f.portal.gotToken)
	}
}

func TestRevokedTokenSignsOut(t *testing.T) {
	f := newFixture(t)
	f.login(t)
	f.portal.err = &ssotypes.UnauthorizedException{}

	if _, err := f.s.Credentials().Retrieve(context.Background()); !errors.Is(err, ErrCredentials) {
		t.Fatalf("Retrieve = %v, want ErrCredentials", err)
	}
	if f.store.Len() != 0 {
		t.Errorf("keychain still holds %d items", f.store.Len())
	}
}

func TestFinishLoginErrors(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want error
	}{
		{"denied", &oidctypes.AccessDeniedException{}, errLoginDenied},
		{"expired", &oidctypes.ExpiredTokenException{}, errLoginExpired},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			f.oidc.pollErrs = []error{tt.err}
			l, err := f.s.StartLogin(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if err := f.s.FinishLogin(context.Background(), l); !errors.Is(err, tt.want) {
				t.Fatalf("FinishLogin = %v, want %v", err, tt.want)
			}
			if f.store.Len() != 0 {
				t.Errorf("keychain holds %d items after a failed sign-in", f.store.Len())
			}
		})
	}
}

func TestLogoutRemovesTokens(t *testing.T) {
	f := newFixture(t)
	f.login(t)
	f.portal.logoutErr = errors.New("offline") // upstream failure must not keep tokens

	if err := f.s.Logout(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.portal.loggedOut != "access-1" || f.store.Len() != 0 {
		t.Errorf("loggedOut %q, keychain items %d", f.portal.loggedOut, f.store.Len())
	}
	if _, err := f.s.Credentials().Retrieve(context.Background()); !errors.Is(err, ErrCredentials) {
		t.Fatalf("Retrieve after logout = %v, want ErrCredentials", err)
	}
}

func TestBeginLoginReportsProgress(t *testing.T) {
	f := newFixture(t)
	if st := f.s.LoginStatus(); st.State != LoginIdle {
		t.Fatalf("initial state = %s", st.State)
	}
	st, err := f.s.BeginLogin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.State != LoginPending || st.UserCode != "ABCD-EFGH" || st.ExpiresAt == nil {
		t.Fatalf("BeginLogin = %+v", st)
	}
	deadline := time.Now().Add(2 * time.Second)
	for f.s.LoginStatus().State == LoginPending && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := f.s.LoginStatus(); got.State != LoginSignedIn {
		t.Fatalf("final status = %+v", got)
	}
}

// BeginLogin must report the sign-in it started (pending, with the user code),
// even when the wait behind it ends at once: the caller shows that code.
func TestBeginLoginReturnsPendingEvenWhenTheWaitEndsAtOnce(t *testing.T) {
	const attempts = 200
	for i := range attempts {
		f := newFixture(t)
		st, err := f.s.BeginLogin(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if st.State != LoginPending || st.UserCode == "" {
			t.Fatalf("attempt %d: BeginLogin = %+v", i, st)
		}
	}
}

func TestLogoutCancelsPendingLogin(t *testing.T) {
	f := newFixture(t)
	block := make(chan struct{})
	f.s.sleep = func(ctx context.Context, _ time.Duration) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-block:
			return nil
		}
	}
	if _, err := f.s.BeginLogin(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Logout(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st := f.s.LoginStatus(); st.State != LoginIdle {
		t.Errorf("status after logout = %+v", st)
	}
	close(block)
}
