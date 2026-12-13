// Package awsx builds AWS clients from the local credential chain (Leapp,
// SSO, env vars, --profile) and turns credential failures into a clear,
// typed error.
package awsx

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/aws/smithy-go"
)

// CredentialsHint is shown whenever AWS rejects or cannot find credentials.
const CredentialsHint = "AWS credentials are missing or expired: start or refresh your Leapp session (or pass --profile) and retry"

// ErrCredentials marks errors caused by missing or expired credentials.
var ErrCredentials = errors.New(CredentialsHint)

// Clients bundles the AWS clients plumb uses.
type Clients struct {
	Logs   *cloudwatchlogs.Client
	STS    *sts.Client
	Region string
}

// Options selects the profile and region; empty values use the SDK defaults.
type Options struct {
	Profile string
	Region  string
}

// New loads the default credential chain and builds clients.
func New(ctx context.Context, opts Options) (*Clients, error) {
	var loaders []func(*awsconfig.LoadOptions) error
	if opts.Profile != "" {
		loaders = append(loaders, awsconfig.WithSharedConfigProfile(opts.Profile))
	}
	if opts.Region != "" {
		loaders = append(loaders, awsconfig.WithRegion(opts.Region))
	}
	cfg, err := awsconfig.LoadDefaultConfig(ctx, loaders...)
	if err != nil {
		return nil, fmt.Errorf("load AWS config: %w", Classify(err))
	}
	if cfg.Region == "" {
		return nil, errors.New("no AWS region: set region in plumb.yaml, AWS_REGION, or your profile")
	}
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
	if err == nil || errors.Is(err, ErrCredentials) {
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
