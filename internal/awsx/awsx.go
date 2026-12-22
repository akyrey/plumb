// Package awsx signs in through AWS IAM Identity Center (SSO), builds AWS
// clients from the resulting short-lived role credentials, and turns
// credential failures into a clear, typed error.
//
// plumb never reads ~/.aws (config, credentials or the SSO cache) and never
// uses credentials from environment variables: the SSO tokens live in the OS
// keychain and role credentials only in memory.
package awsx

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/aws/smithy-go"
)

// CredentialsHint is shown whenever AWS rejects or cannot find credentials.
const CredentialsHint = "AWS SSO session is missing or expired: sign in again (Sign in button, or `plumb login`) and retry"

// ErrCredentials marks errors caused by missing or expired credentials.
var ErrCredentials = errors.New(CredentialsHint)

// Clients bundles the AWS clients plumb uses.
type Clients struct {
	Logs   *cloudwatchlogs.Client
	STS    *sts.Client
	Region string
}

// Options selects the region and where credentials come from.
type Options struct {
	Region      string
	Credentials aws.CredentialsProvider
}

// New builds clients. The AWS config is assembled by hand rather than with
// config.LoadDefaultConfig, so no shared config file, credentials file or
// environment credential is ever consulted.
func New(opts Options) (*Clients, error) {
	if opts.Region == "" {
		return nil, errors.New("no AWS region: set region (or sso.region) in plumb.yaml, or pass --region")
	}
	if opts.Credentials == nil {
		return nil, errors.New("no AWS credentials provider")
	}
	cfg := aws.Config{Region: opts.Region, Credentials: opts.Credentials}
	return &Clients{
		Logs:   cloudwatchlogs.NewFromConfig(cfg),
		STS:    sts.NewFromConfig(cfg),
		Region: cfg.Region,
	}, nil
}

// Identity is the caller identity shown in the UI header.
type Identity struct {
	Account string `json:"account"`
	ARN     string `json:"arn"`
	UserID  string `json:"userId"`
	Region  string `json:"region"`
}

// IdentityGetter is the subset of the STS client used here.
type IdentityGetter interface {
	GetCallerIdentity(ctx context.Context, in *sts.GetCallerIdentityInput, optFns ...func(*sts.Options)) (*sts.GetCallerIdentityOutput, error)
}

// WhoAmI returns the active caller identity.
func WhoAmI(ctx context.Context, api IdentityGetter, region string) (Identity, error) {
	out, err := api.GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{})
	if err != nil {
		return Identity{}, fmt.Errorf("get caller identity: %w", Classify(err))
	}
	return Identity{
		Account: aws.ToString(out.Account),
		ARN:     aws.ToString(out.Arn),
		UserID:  aws.ToString(out.UserId),
		Region:  region,
	}, nil
}

var credentialCodes = map[string]bool{
	"ExpiredToken":                true,
	"ExpiredTokenException":       true,
	"InvalidClientTokenId":        true,
	"UnrecognizedClientException": true,
	"InvalidSignatureException":   true,
	"SignatureDoesNotMatch":       true,
	"MissingAuthenticationToken":  true,
}

var credentialPhrases = []string{
	"failed to retrieve credentials",
	"failed to refresh cached credentials",
	"no valid providers in chain",
	"get identity: get credentials",
	"the security token included in the request is expired",
	"anonymous credentials",
}

// Classify wraps err with ErrCredentials when it is a credentials problem,
// so callers can use errors.Is. Other errors are returned unchanged.
func Classify(err error) error {
	// The SDK wraps a provider's error in "failed to refresh cached
	// credentials": a role not chosen yet must not read as a sign-in problem.
	if err == nil || errors.Is(err, ErrCredentials) || errors.Is(err, ErrRoleNotChosen) {
		return err
	}
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) && credentialCodes[apiErr.ErrorCode()] {
		return fmt.Errorf("%w (%s)", ErrCredentials, apiErr.ErrorCode())
	}
	msg := strings.ToLower(err.Error())
	for _, phrase := range credentialPhrases {
		if strings.Contains(msg, phrase) {
			return fmt.Errorf("%w (%v)", ErrCredentials, err)
		}
	}
	return err
}
