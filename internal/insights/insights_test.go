package insights

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"
	"github.com/aws/smithy-go"

	"github.com/akyrey/plumb/internal/awsx"
)

type fakeAPI struct {
	mu       sync.Mutex
	started  *cloudwatchlogs.StartQueryInput
	statuses []types.QueryStatus
	polls    int
	stopped  bool
	startErr error
	stopErr  error
}

func (f *fakeAPI) StartQuery(_ context.Context, in *cloudwatchlogs.StartQueryInput, _ ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.StartQueryOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.startErr != nil {
		return nil, f.startErr
	}
	f.started = in
	return &cloudwatchlogs.StartQueryOutput{QueryId: aws.String("q1")}, nil
}

func (f *fakeAPI) GetQueryResults(context.Context, *cloudwatchlogs.GetQueryResultsInput, ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.GetQueryResultsOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	st := f.statuses[min(f.polls, len(f.statuses)-1)]
	f.polls++
	return &cloudwatchlogs.GetQueryResultsOutput{
		Status:     st,
		Statistics: &types.QueryStatistics{BytesScanned: 2048, RecordsMatched: 1},
		Results: [][]types.ResultField{{
			{Field: aws.String("@timestamp"), Value: aws.String("2026-12-11 23:23:13.574")},
			{Field: aws.String("@message"), Value: aws.String(`{"type":"api_gateway"}`)},
			{Field: aws.String("@ptr"), Value: aws.String("ptr")},
		}},
	}, nil
}

func (f *fakeAPI) StopQuery(context.Context, *cloudwatchlogs.StopQueryInput, ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.StopQueryOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped = true
	return &cloudwatchlogs.StopQueryOutput{}, f.stopErr
}

type fakeClassifier struct{}

func (fakeClassifier) Classify(message string) string {
	if strings.Contains(message, `"api_gateway"`) {
		return "gateway"
	}
	return "other"
}

func request() Request {
	end := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	return Request{Query: "fields @message", LogGroups: []string{"/production/services/a"}, Start: end.Add(-time.Hour), End: end}
}

func TestRunPollsUntilComplete(t *testing.T) {
	api := &fakeAPI{statuses: []types.QueryStatus{types.QueryStatusScheduled, types.QueryStatusRunning, types.QueryStatusComplete}}
	svc := NewService(api, fakeClassifier{}, WithPolling(time.Millisecond, 2*time.Millisecond))
	res, err := svc.Run(context.Background(), request())
	if err != nil {
		t.Fatal(err)
	}
	if api.polls != 3 || res.Stats.BytesScanned != 2048 {
		t.Errorf("polls=%d stats=%+v", api.polls, res.Stats)
	}
	row := res.Rows[0]
	if strings.Join(res.Fields, ",") != "@timestamp,@message" {
		t.Errorf("fields = %v", res.Fields)
	}
	if row[FieldSource] != "gateway" || row[FieldPtr] != "" {
		t.Errorf("row = %+v", row)
	}
	if aws.ToInt32(api.started.Limit) != DefaultLimit || aws.ToInt64(api.started.StartTime) != request().Start.Unix() {
		t.Errorf("start input = %+v", api.started)
	}
}

func TestRunFailedStatus(t *testing.T) {
	api := &fakeAPI{statuses: []types.QueryStatus{types.QueryStatusFailed}}
	_, err := NewService(api, nil).Run(context.Background(), request())
	if err == nil || !strings.Contains(err.Error(), "Failed") {
		t.Fatalf("got %v", err)
	}
}

func TestRunCancelStopsQuery(t *testing.T) {
	api := &fakeAPI{statuses: []types.QueryStatus{types.QueryStatusRunning}}
	svc := NewService(api, nil, WithPolling(50*time.Millisecond, 50*time.Millisecond))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if _, err := svc.Run(ctx, request()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v", err)
	}
	if !api.stopped {
		t.Error("query was not stopped")
	}
}

func TestStartValidation(t *testing.T) {
	svc := NewService(&fakeAPI{}, nil)
	r := request()
	r.LogGroups = nil
	if _, err := svc.Start(context.Background(), r); err == nil {
		t.Error("no log groups should fail")
	}
	r = request()
	r.LogGroups = make([]string, MaxLogGroups+1)
	if _, err := svc.Start(context.Background(), r); err == nil {
		t.Error("too many log groups should fail")
	}
	r = request()
	r.End = r.Start
	if _, err := svc.Start(context.Background(), r); err == nil {
		t.Error("empty range should fail")
	}
	r = request()
	r.Limit = 50000
	api := &fakeAPI{}
	if _, err := NewService(api, nil).Start(context.Background(), r); err != nil || aws.ToInt32(api.started.Limit) != MaxLimit {
		t.Errorf("limit not capped: %v", err)
	}
}

func TestStartCredentialError(t *testing.T) {
	api := &fakeAPI{startErr: &smithy.GenericAPIError{Code: "ExpiredTokenException"}}
	_, err := NewService(api, nil).Start(context.Background(), request())
	if !errors.Is(err, awsx.ErrCredentials) {
		t.Fatalf("got %v", err)
	}
}

func TestStopIgnoresFinishedQuery(t *testing.T) {
	svc := NewService(&fakeAPI{stopErr: &types.InvalidParameterException{Message: aws.String("finished")}}, nil)
	if err := svc.Stop(context.Background(), "q1"); err != nil {
		t.Errorf("got %v", err)
	}
	svc = NewService(&fakeAPI{stopErr: errors.New("boom")}, nil)
	if err := svc.Stop(context.Background(), "q1"); err == nil {
		t.Error("want error")
	}
}

type cancellingAPI struct {
	fakeAPI
	cancel context.CancelFunc
}

func (c *cancellingAPI) GetQueryResults(ctx context.Context, _ *cloudwatchlogs.GetQueryResultsInput, _ ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.GetQueryResultsOutput, error) {
	c.cancel()
	return nil, ctx.Err()
}

func TestRunStopsQueryWhenContextEndsDuringPoll(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	api := &cancellingAPI{cancel: cancel}
	_, err := NewService(api, nil).Run(ctx, request())
	if !errors.Is(err, context.Canceled) || !api.stopped {
		t.Fatalf("err=%v stopped=%v", err, api.stopped)
	}
}
