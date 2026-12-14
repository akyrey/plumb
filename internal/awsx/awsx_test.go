package awsx

import (
	"context"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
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

func TestNewBuildsClients(t *testing.T) {
	creds := credentials.NewStaticCredentialsProvider("AKIDEXAMPLE", "secret", "")
	c, err := New(Options{Region: "eu-south-1", Credentials: creds})
	if err != nil || c.Region != "eu-south-1" || c.Logs == nil || c.STS == nil {
		t.Fatalf("New = %+v, %v", c, err)
	}
}

func TestNewValidatesOptions(t *testing.T) {
	creds := credentials.NewStaticCredentialsProvider("AKIDEXAMPLE", "secret", "")
	if _, err := New(Options{Credentials: creds}); err == nil {
		t.Error("want missing region error")
	}
	if _, err := New(Options{Region: "eu-west-1"}); err == nil {
		t.Error("want missing credentials error")
	}
}
