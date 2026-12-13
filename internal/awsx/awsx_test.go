package awsx

import (
	"context"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/aws/smithy-go"
)

func TestClassify(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"expired token api error", &smithy.GenericAPIError{Code: "ExpiredTokenException", Message: "expired"}, true},
		{"chain failure", errors.New("operation error: failed to retrieve credentials: no profile"), true},
		{"throttling", &smithy.GenericAPIError{Code: "ThrottlingException"}, false},
		{"already classified", ErrCredentials, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Classify(tt.err)
			if errors.Is(got, ErrCredentials) != tt.want {
				t.Errorf("Classify(%v) = %v", tt.err, got)
			}
		})
	}
}

type fakeSTS struct {
	out *sts.GetCallerIdentityOutput
	err error
}

func (f fakeSTS) GetCallerIdentity(context.Context, *sts.GetCallerIdentityInput, ...func(*sts.Options)) (*sts.GetCallerIdentityOutput, error) {
	return f.out, f.err
}

func TestWhoAmI(t *testing.T) {
	id, err := WhoAmI(context.Background(), fakeSTS{out: &sts.GetCallerIdentityOutput{
		Account: aws.String("123"), Arn: aws.String("arn:aws:sts::123:assumed-role/dev/me"), UserId: aws.String("AID"),
	}}, "eu-west-1")
	if err != nil || id.Account != "123" || id.Region != "eu-west-1" {
		t.Fatalf("got %+v, %v", id, err)
	}
	_, err = WhoAmI(context.Background(), fakeSTS{err: &smithy.GenericAPIError{Code: "ExpiredToken"}}, "x")
	if !errors.Is(err, ErrCredentials) {
		t.Fatalf("want credentials error, got %v", err)
	}
}

func isolateAWSEnv(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("AWS_CONFIG_FILE", dir+"/config")
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", dir+"/credentials")
	t.Setenv("AWS_PROFILE", "")
	t.Setenv("AWS_REGION", "")
	t.Setenv("AWS_DEFAULT_REGION", "")
}

func TestNewUsesRegionOption(t *testing.T) {
	isolateAWSEnv(t)
	t.Setenv("AWS_ACCESS_KEY_ID", "AKIDEXAMPLE")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "secret")
	c, err := New(context.Background(), Options{Region: "eu-south-1"})
	if err != nil || c.Region != "eu-south-1" || c.Logs == nil || c.STS == nil {
		t.Fatalf("New = %+v, %v", c, err)
	}
}

func TestNewWithoutRegionFails(t *testing.T) {
	isolateAWSEnv(t)
	if _, err := New(context.Background(), Options{}); err == nil {
		t.Fatal("want missing region error")
	}
}

func TestNewUnknownProfileFails(t *testing.T) {
	isolateAWSEnv(t)
	if _, err := New(context.Background(), Options{Profile: "does-not-exist", Region: "eu-west-1"}); err == nil {
		t.Fatal("want unknown profile error")
	}
}
