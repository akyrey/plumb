// Package demo is an in-memory stand-in for CloudWatch Logs and STS, used by
// `plumb serve --demo` and the E2E tests. It generates synthetic entries in
// the shape of the example config's Access, Gateway and Application logs
// and evaluates the subset of Insights the tool generates. It is not a
// faithful Insights clone.
package demo

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"
	"github.com/aws/aws-sdk-go-v2/service/sts"

	"github.com/akyrey/plumb/internal/fields"
	"github.com/akyrey/plumb/internal/livetail"
)

// Account is the fake AWS account ID shown in demo mode.
const Account = "000000000000"

const arnPrefix = "arn:aws:logs:eu-west-1:" + Account + ":log-group:"

type queryState struct {
	rows  []output
	stats types.QueryStatistics
	polls int
}

// Backend implements the AWS APIs plumb uses.
type Backend struct {
	mu      sync.Mutex
	events  []Event
	queries map[string]*queryState
	seq     int
	now     func() time.Time
	// TailEvery is the interval between Live Tail batches.
	TailEvery time.Duration
}

// NewBackend generates days of demo data ending at now.
func NewBackend(now time.Time, days int) *Backend {
	return &Backend{
		events:    Generate(now, days, 42),
		queries:   map[string]*queryState{},
		now:       time.Now,
		TailEvery: time.Second,
	}
}

// DescribeLogGroups lists the demo log groups.
func (b *Backend) DescribeLogGroups(_ context.Context, in *cloudwatchlogs.DescribeLogGroupsInput, _ ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.DescribeLogGroupsOutput, error) {
	var groups []types.LogGroup
	for _, env := range envs {
		for _, app := range apps {
			name := LogGroupName(env, app)
			if p := aws.ToString(in.LogGroupNamePrefix); p != "" && !strings.HasPrefix(name, p) {
				continue
			}
			groups = append(groups, types.LogGroup{LogGroupName: aws.String(name), LogGroupArn: aws.String(arnPrefix + name)})
		}
	}
	return &cloudwatchlogs.DescribeLogGroupsOutput{LogGroups: groups}, nil
}

// StartQuery evaluates the query immediately and stores its results.
func (b *Backend) StartQuery(_ context.Context, in *cloudwatchlogs.StartQueryInput, _ ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.StartQueryOutput, error) {
	start := time.Unix(aws.ToInt64(in.StartTime), 0)
	end := time.Unix(aws.ToInt64(in.EndTime), 0)
	var recs []Record
	var bytes float64
	for _, ev := range b.events {
		if !slices.Contains(in.LogGroupNames, ev.LogGroup) || ev.Time.Before(start) || ev.Time.After(end) {
			continue
		}
		bytes += float64(len(ev.Message))
		recs = append(recs, Record{JSON: fields.ParseMessage(ev.Message), Computed: map[string]any{
			"@timestamp": ev.Time, "@message": ev.Message, "@log": Account + ":" + ev.LogGroup, "@logStream": "app/main",
		}})
	}
	slices.SortStableFunc(recs, func(a, c Record) int {
		ta, _ := a.Computed["@timestamp"].(time.Time)
		tc, _ := c.Computed["@timestamp"].(time.Time)
		return tc.Compare(ta)
	})
	rows, err := Execute(aws.ToString(in.QueryString), recs, int(aws.ToInt32(in.Limit)))
	if err != nil {
		return nil, &types.MalformedQueryException{Message: aws.String(err.Error())}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.seq++
	id := fmt.Sprintf("demo-%d", b.seq)
	b.queries[id] = &queryState{rows: rows, stats: types.QueryStatistics{
		BytesScanned: bytes, RecordsScanned: float64(len(recs)), RecordsMatched: float64(len(rows)),
	}}
	return &cloudwatchlogs.StartQueryOutput{QueryId: aws.String(id)}, nil
}

// GetQueryResults reports Running once, then Complete.
func (b *Backend) GetQueryResults(_ context.Context, in *cloudwatchlogs.GetQueryResultsInput, _ ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.GetQueryResultsOutput, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	q, ok := b.queries[aws.ToString(in.QueryId)]
	if !ok {
		return nil, &types.ResourceNotFoundException{Message: aws.String("unknown query")}
	}
	q.polls++
	out := &cloudwatchlogs.GetQueryResultsOutput{Status: types.QueryStatusComplete, Statistics: &q.stats}
	if q.polls == 1 {
		out.Status = types.QueryStatusRunning
	}
	for _, row := range q.rows {
		var fieldsList []types.ResultField
		for _, k := range row.keys {
			fieldsList = append(fieldsList, types.ResultField{Field: aws.String(k), Value: aws.String(row.vals[k])})
		}
		out.Results = append(out.Results, fieldsList)
	}
	return out, nil
}

// StopQuery forgets a query.
func (b *Backend) StopQuery(_ context.Context, in *cloudwatchlogs.StopQueryInput, _ ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.StopQueryOutput, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.queries, aws.ToString(in.QueryId))
	return &cloudwatchlogs.StopQueryOutput{Success: true}, nil
}

// GetCallerIdentity returns a demo identity.
func (b *Backend) GetCallerIdentity(context.Context, *sts.GetCallerIdentityInput, ...func(*sts.Options)) (*sts.GetCallerIdentityOutput, error) {
	return &sts.GetCallerIdentityOutput{
		Account: aws.String(Account),
		Arn:     aws.String("arn:aws:sts::" + Account + ":assumed-role/demo/plumb-demo"),
		UserId:  aws.String("DEMO"),
	}, nil
}

// Tail emits freshly generated entries for the selected log groups. The
// filter pattern is not evaluated.
func (b *Backend) Tail(ctx context.Context, arns []string, _ string, deliver func(livetail.Batch)) error {
	if len(arns) == 0 || len(arns) > livetail.MaxLogGroups {
		return fmt.Errorf("live tail needs between 1 and %d log groups", livetail.MaxLogGroups)
	}
	b.mu.Lock()
	b.seq++
	seed := uint64(b.seq)
	b.mu.Unlock()
	tick := time.NewTicker(b.TailEvery)
	defer tick.Stop()
	for i := uint64(0); ; i++ {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
		group := strings.TrimPrefix(arns[int(i)%len(arns)], arnPrefix)
		env := strings.Split(strings.TrimPrefix(group, "/"), "/")[0]
		evs := request(newRand(seed+i), group, env, b.now())
		batch := livetail.Batch{}
		for _, ev := range evs {
			batch.Events = append(batch.Events, livetail.Event{Timestamp: ev.Time.UnixMilli(), LogGroup: arnPrefix + group, Message: ev.Message})
		}
		deliver(batch)
	}
}
