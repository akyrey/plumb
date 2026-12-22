package awsx

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sso"
	ssotypes "github.com/aws/aws-sdk-go-v2/service/sso/types"
)

// A session may leave its account and role empty: after signing in, the
// user picks them from the accounts and roles the access portal offers.

// ErrRoleNotChosen is returned while the session in use is signed in but has
// no account and role yet. It is not a credentials problem: signing in again
// would not help.
var ErrRoleNotChosen = errors.New("signed in to AWS SSO: choose the account and role (permission set) to read logs with")

// maxPortalPages bounds the pages read from one access portal listing.
const maxPortalPages = 100

// Account is an AWS account the signed-in user can open.
type Account struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email,omitempty"`
}

// Accounts lists the accounts the signed-in user can open, by name.
func (s *Session) Accounts(ctx context.Context) ([]Account, error) {
	token, err := s.accessToken(ctx)
	if err != nil {
		return nil, err
	}
	out := []Account{}
	var next *string
	for range maxPortalPages {
		page, err := s.portal.ListAccounts(ctx, &sso.ListAccountsInput{AccessToken: aws.String(token), NextToken: next})
		if err != nil {
			return nil, s.portalError("list AWS accounts", err)
		}
		for _, a := range page.AccountList {
			out = append(out, Account{ID: aws.ToString(a.AccountId), Name: aws.ToString(a.AccountName), Email: aws.ToString(a.EmailAddress)})
		}
		if next = page.NextToken; aws.ToString(next) == "" {
			break
		}
	}
	slices.SortFunc(out, func(a, b Account) int { return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID)) })
	return out, nil
}

// AccountRoles lists the roles (permission sets) the signed-in user can
// assume in accountID, by name.
func (s *Session) AccountRoles(ctx context.Context, accountID string) ([]string, error) {
	token, err := s.accessToken(ctx)
	if err != nil {
		return nil, err
	}
	out := []string{}
	var next *string
	for range maxPortalPages {
		page, err := s.portal.ListAccountRoles(ctx, &sso.ListAccountRolesInput{
			AccessToken: aws.String(token), AccountId: aws.String(accountID), NextToken: next,
		})
		if err != nil {
			return nil, s.portalError("list roles in account "+accountID, err)
		}
		for _, r := range page.RoleList {
			out = append(out, aws.ToString(r.RoleName))
		}
		if next = page.NextToken; aws.ToString(next) == "" {
			break
		}
	}
	slices.Sort(out)
	return out, nil
}

// portalError signs out when the portal no longer accepts the token.
func (s *Session) portalError(what string, err error) error {
	var unauthorized *ssotypes.UnauthorizedException
	if errors.As(err, &unauthorized) {
		s.forget()
		return errSessionExpired
	}
	return fmt.Errorf("%s: %w", what, Classify(err))
}
