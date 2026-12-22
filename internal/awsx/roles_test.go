package awsx

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	ssotypes "github.com/aws/aws-sdk-go-v2/service/sso/types"

	"github.com/akyrey/plumb/internal/config"
)

func newFixtureWithoutRole(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	noRole := config.SSO{StartURL: testSSO.StartURL, Region: testSSO.Region}
	f.s = newSession(noRole, f.oidc, f.portal, f.store)
	f.s.now = func() time.Time { return f.now }
	f.s.sleep = func(ctx context.Context, _ time.Duration) error { return ctx.Err() }
	return f
}

func TestRetrieveWithoutRoleAsksToSignInFirst(t *testing.T) {
	f := newFixtureWithoutRole(t)
	_, err := f.s.Credentials().Retrieve(context.Background())
	if !errors.Is(err, ErrCredentials) || errors.Is(err, ErrRoleNotChosen) {
		t.Fatalf("Retrieve before sign-in = %v, want ErrCredentials", err)
	}
}

func TestRetrieveWithoutRoleAfterSignInIsRoleNotChosen(t *testing.T) {
	f := newFixtureWithoutRole(t)
	f.login(t)
	_, err := f.s.Credentials().Retrieve(context.Background())
	if !errors.Is(err, ErrRoleNotChosen) {
		t.Fatalf("Retrieve = %v, want ErrRoleNotChosen", err)
	}
	// The SDK wraps provider errors in "failed to refresh cached credentials".
	if got := Classify(err); errors.Is(got, ErrCredentials) {
		t.Errorf("Classify(%v) reads as a credentials problem", err)
	}
}

func TestAccountsListsEveryPageByName(t *testing.T) {
	f := newFixtureWithoutRole(t)
	f.portal.accounts = []ssotypes.AccountInfo{
		{AccountId: aws.String("333333333333"), AccountName: aws.String("prod")},
		{AccountId: aws.String("111111111111"), AccountName: aws.String("dev"), EmailAddress: aws.String("dev@example.com")},
		{AccountId: aws.String("222222222222"), AccountName: aws.String("staging")},
	}
	f.login(t)

	got, err := f.s.Accounts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(got))
	for i, a := range got {
		names[i] = a.Name
	}
	if !slices.Equal(names, []string{"dev", "prod", "staging"}) || got[0].Email != "dev@example.com" || f.portal.gotToken != "access-1" {
		t.Errorf("Accounts = %+v (token %q)", got, f.portal.gotToken)
	}
}

func TestAccountRolesSorted(t *testing.T) {
	f := newFixtureWithoutRole(t)
	f.portal.roles = map[string][]string{"111111111111": {"ReadOnly", "Admin"}}
	f.login(t)

	got, err := f.s.AccountRoles(context.Background(), "111111111111")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"Admin", "ReadOnly"}) {
		t.Errorf("AccountRoles = %v", got)
	}
}

func TestAccountsNeedSignIn(t *testing.T) {
	f := newFixtureWithoutRole(t)
	if _, err := f.s.Accounts(context.Background()); !errors.Is(err, ErrCredentials) {
		t.Fatalf("Accounts before sign-in = %v, want ErrCredentials", err)
	}
}

func TestAccountsRejectedTokenSignsOut(t *testing.T) {
	f := newFixtureWithoutRole(t)
	f.login(t)
	f.portal.listErr = &ssotypes.UnauthorizedException{}

	if _, err := f.s.Accounts(context.Background()); !errors.Is(err, ErrCredentials) {
		t.Fatalf("Accounts = %v, want ErrCredentials", err)
	}
	if f.store.Len() != 0 {
		t.Errorf("keychain still holds %d items after the portal rejected the token", f.store.Len())
	}
}
