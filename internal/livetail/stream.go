package livetail

import (
	"context"
	"errors"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"

	"github.com/akyrey/plumb/internal/awsx"
)

// MaxLogGroups is the StartLiveTail limit.
const MaxLogGroups = 10

// Event is one tailed Log Entry.
type Event struct {
	Timestamp int64  `json:"timestamp"`
	LogGroup  string `json:"logGroup"`
	Message   string `json:"message"`
	Source    string `json:"source,omitempty"`
}

// Batch is a set of events delivered together, plus whether CloudWatch
// sampled them because the stream exceeded its rate limit.
type Batch struct {
	Events  []Event `json:"events"`
	Sampled bool    `json:"sampled"`
}

// Starter opens a live tail session and delivers batches until ctx ends or
// the session closes. It returns the terminal error, if any.
type Starter interface {
	Tail(ctx context.Context, logGroupARNs []string, pattern string, deliver func(Batch)) error
}

// API is the subset of the CloudWatch Logs client used for Live Tail.
type API interface {
	StartLiveTail(ctx context.Context, in *cloudwatchlogs.StartLiveTailInput, optFns ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.StartLiveTailOutput, error)
}

// SDKStarter implements Starter with the AWS SDK.
type SDKStarter struct {
	API API
}

// Tail implements Starter.
func (s SDKStarter) Tail(ctx context.Context, arns []string, pattern string, deliver func(Batch)) error {
	if len(arns) == 0 || len(arns) > MaxLogGroups {
		return fmt.Errorf("live tail needs between 1 and %d log groups, got %d", MaxLogGroups, len(arns))
	}
	in := &cloudwatchlogs.StartLiveTailInput{LogGroupIdentifiers: arns}
	if pattern != "" {
		in.LogEventFilterPattern = aws.String(pattern)
	}
	out, err := s.API.StartLiveTail(ctx, in)
	if err != nil {
		return fmt.Errorf("start live tail: %w", awsx.Classify(err))
	}
	stream := out.GetStream()
	defer stream.Close()
	for {
		select {
		case <-ctx.Done():
			return nil
		case ev, ok := <-stream.Events():
			if !ok {
				if err := stream.Err(); err != nil && !errors.Is(err, context.Canceled) {
					return fmt.Errorf("live tail stream: %w", awsx.Classify(err))
				}
				return nil
			}
			if upd, ok := ev.(*types.StartLiveTailResponseStreamMemberSessionUpdate); ok {
				deliver(toBatch(upd.Value))
			}
		}
	}
}

func toBatch(u types.LiveTailSessionUpdate) Batch {
	b := Batch{Events: make([]Event, 0, len(u.SessionResults))}
	if u.SessionMetadata != nil {
		b.Sampled = u.SessionMetadata.Sampled
	}
	for _, r := range u.SessionResults {
		b.Events = append(b.Events, Event{
			Timestamp: aws.ToInt64(r.Timestamp),
			LogGroup:  aws.ToString(r.LogGroupIdentifier),
			Message:   aws.ToString(r.Message),
		})
	}
	return b
}
