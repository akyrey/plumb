// Package insights runs Logs Insights queries: start, poll, stop, and turn
// raw results into tagged rows.
package insights

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"

	"github.com/akyrey/plumb/internal/awsx"
	"github.com/akyrey/plumb/internal/fields"
)

// Insights service limits.
const (
	MaxLogGroups = 50
	MaxLimit     = 10000
	DefaultLimit = 1000
	stopTimeout  = 5 * time.Second
)

// Field names in result rows.
const (
	FieldMessage = "@message"
	FieldPtr     = "@ptr"
	FieldSource  = "@source"
)

// API is the subset of the CloudWatch Logs client used to run queries.
type API interface {
	StartQuery(ctx context.Context, in *cloudwatchlogs.StartQueryInput, optFns ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.StartQueryOutput, error)
	GetQueryResults(ctx context.Context, in *cloudwatchlogs.GetQueryResultsInput, optFns ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.GetQueryResultsOutput, error)
	StopQuery(ctx context.Context, in *cloudwatchlogs.StopQueryInput, optFns ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.StopQueryOutput, error)
}

// Classifier tags entries with their Log Source.
type Classifier interface {
	Classify(entry map[string]any) string
}

// Request starts one query.
type Request struct {
	Query     string
	LogGroups []string
	Start     time.Time
	End       time.Time
	Limit     int
}

// Status of a query, as reported by Insights.
type Status string

// Terminal reports whether the query has stopped running.
func (s Status) Terminal() bool {
	return s != Status(types.QueryStatusScheduled) && s != Status(types.QueryStatusRunning)
}

// Stats summarises what a query scanned.
type Stats struct {
	BytesScanned   float64 `json:"bytesScanned"`
	RecordsMatched float64 `json:"recordsMatched"`
	RecordsScanned float64 `json:"recordsScanned"`
}

// Row is one result row: field name -> value.
type Row map[string]string

// Result is a (possibly partial) snapshot of a query's results.
type Result struct {
	Status Status `json:"status"`
	// Fields lists result columns in the order Insights returned them
	// (Rows are maps, which lose that order).
	Fields []string `json:"fields"`
	Rows   []Row    `json:"rows"`
	Stats  Stats    `json:"stats"`
}

// Service runs queries against Insights.
type Service struct {
	api        API
	classifier Classifier
	pollEvery  time.Duration
	pollMax    time.Duration
}

// Option configures a Service.
type Option func(*Service)

// WithPolling sets the initial and maximum poll interval used by Wait.
func WithPolling(initial, maxInterval time.Duration) Option {
	return func(s *Service) { s.pollEvery, s.pollMax = initial, maxInterval }
}

// NewService returns a Service.
func NewService(api API, classifier Classifier, opts ...Option) *Service {
	s := &Service{api: api, classifier: classifier, pollEvery: 250 * time.Millisecond, pollMax: 2 * time.Second}
	for _, o := range opts {
		o(s)
	}
	return s
}

// Start validates and starts a query, returning its ID.
func (s *Service) Start(ctx context.Context, r Request) (string, error) {
	if err := validate(r); err != nil {
		return "", err
	}
	limit := r.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}
	out, err := s.api.StartQuery(ctx, &cloudwatchlogs.StartQueryInput{
		QueryString:   aws.String(r.Query),
		LogGroupNames: r.LogGroups,
		StartTime:     aws.Int64(r.Start.Unix()),
		EndTime:       aws.Int64(r.End.Unix()),
		Limit:         aws.Int32(int32(min(limit, MaxLimit))),
	})
	if err != nil {
		return "", fmt.Errorf("start query: %w", awsx.Classify(err))
	}
	return aws.ToString(out.QueryId), nil
}

func validate(r Request) error {
	switch {
	case len(r.LogGroups) == 0:
		return errors.New("select at least one App")
	case len(r.LogGroups) > MaxLogGroups:
		return fmt.Errorf("a query can span at most %d log groups, got %d", MaxLogGroups, len(r.LogGroups))
	case !r.End.After(r.Start):
		return errors.New("time range end must be after its start")
	}
	return nil
}

// Poll returns the current results of a query.
func (s *Service) Poll(ctx context.Context, id string) (Result, error) {
	out, err := s.api.GetQueryResults(ctx, &cloudwatchlogs.GetQueryResultsInput{QueryId: aws.String(id)})
	if err != nil {
		return Result{}, fmt.Errorf("get query results: %w", awsx.Classify(err))
	}
	rows, order := s.rows(out.Results)
	res := Result{Status: Status(out.Status), Fields: order, Rows: rows}
	if st := out.Statistics; st != nil {
		res.Stats = Stats{BytesScanned: st.BytesScanned, RecordsMatched: st.RecordsMatched, RecordsScanned: st.RecordsScanned}
	}
	return res, nil
}

// Stop cancels a running query. Stopping a finished query is not an error.
func (s *Service) Stop(ctx context.Context, id string) error {
	_, err := s.api.StopQuery(ctx, &cloudwatchlogs.StopQueryInput{QueryId: aws.String(id)})
	var invalid *types.InvalidParameterException
	if err != nil && !errors.As(err, &invalid) {
		return fmt.Errorf("stop query: %w", awsx.Classify(err))
	}
	return nil
}

// Run starts a query and waits for it to finish, stopping it if ctx ends.
func (s *Service) Run(ctx context.Context, r Request) (Result, error) {
	id, err := s.Start(ctx, r)
	if err != nil {
		return Result{}, err
	}
	interval := s.pollEvery
	for {
		res, err := s.Poll(ctx, id)
		if err != nil {
			if ctx.Err() != nil {
				s.stopDetached(ctx, id)
				return Result{}, ctx.Err()
			}
			return Result{}, err
		}
		if res.Status.Terminal() {
			if res.Status != Status(types.QueryStatusComplete) {
				return res, fmt.Errorf("query %s", res.Status)
			}
			return res, nil
		}
		select {
		case <-ctx.Done():
			s.stopDetached(ctx, id)
			return Result{}, ctx.Err()
		case <-time.After(interval):
		}
		interval = min(interval*2, s.pollMax)
	}
}

// stopDetached stops a query after ctx ended, so abandoned queries are not
// left running (and billed) until Insights times them out.
func (s *Service) stopDetached(ctx context.Context, id string) {
	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), stopTimeout)
	defer cancel()
	if err := s.Stop(stopCtx, id); err != nil {
		slog.Warn("stop abandoned query", "id", id, "err", err)
	}
}

func (s *Service) rows(results [][]types.ResultField) ([]Row, []string) {
	rows := make([]Row, 0, len(results))
	order := []string{}
	seen := map[string]bool{}
	for _, fieldsList := range results {
		row := make(Row, len(fieldsList)+1)
		for _, f := range fieldsList {
			name := aws.ToString(f.Field)
			if name == FieldPtr {
				continue
			}
			row[name] = aws.ToString(f.Value)
			if !seen[name] {
				seen[name] = true
				order = append(order, name)
			}
		}
		if msg, ok := row[FieldMessage]; ok && s.classifier != nil {
			row[FieldSource] = s.classifier.Classify(fields.ParseMessage(msg))
		}
		rows = append(rows, row)
	}
	return rows, order
}
