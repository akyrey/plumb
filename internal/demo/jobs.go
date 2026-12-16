package demo

import (
	"maps"
	"math/rand/v2"
	"time"
)

var jobNames = []string{"SyncOrderToWarehouse", "SendOrderConfirmation", "RecalculateCartTotals"}

// Shares of queued Jobs, in percent, that fail once and are retried, or
// never log a finish (killed or timed out).
const (
	retriedPct    = 20
	unfinishedPct = 6
	retryBackoff  = 10 * time.Second
)

// queueJob writes the lifecycle of one queued Job, starting at offset from
// the Request: job.processing, a line while it runs, then job.processed or
// job.failed. A failed attempt is retried once with the same UUID.
func queueJob(rng *rand.Rand, e *emitter, group, env string, extra map[string]any, offset time.Duration) {
	ctx := map[string]any{"job": jobNames[rng.IntN(len(jobNames))], "job_uuid": uuid(rng)}
	roll := rng.IntN(100)
	at := offset
	if roll < retriedPct {
		at = jobAttempt(rng, e, group, env, extra, ctx, at, "job.failed") + retryBackoff
	}
	end := "job.processed"
	if roll >= retriedPct && roll < retriedPct+unfinishedPct {
		end = ""
	}
	jobAttempt(rng, e, group, env, extra, ctx, at, end)
}

// jobAttempt writes one attempt and returns when it ended. An empty end
// writes no finish line.
func jobAttempt(rng *rand.Rand, e *emitter, group, env string, extra, ctx map[string]any, at time.Duration, end string) time.Duration {
	runtime := time.Duration(200+rng.IntN(2800)) * time.Millisecond
	e.add(group, at, appLine(env, "INFO", "job.processing", ctx, extra))
	e.add(group, at+runtime/2, appLine(env, "DEBUG", "warehouse.payload.built", withField(ctx, "lines", 1+rng.IntN(20)), extra))
	switch end {
	case "job.failed":
		failed := withField(ctx, "exception", map[string]any{"class": `GuzzleHttp\Exception\ConnectException`, "message": "cURL error 28: timed out"})
		e.add(group, at+runtime, appLine(env, "ERROR", end, failed, extra))
	case "job.processed":
		e.add(group, at+runtime, appLine(env, "INFO", end, ctx, extra))
	}
	return at + runtime
}

// callPayments writes what payments-api logs when the Request calls it with
// the same request id, so the Request spans two Apps.
func callPayments(rng *rand.Rand, e *emitter, env, reqID string, offset time.Duration, extra map[string]any) {
	group := LogGroupName(env, "payments-api")
	latency := 30 + rng.Float64()*120
	e.add(group, offset, appLine(env, "INFO", "payment.authorised", map[string]any{"amount": 1000 + rng.IntN(9000)}, extra))
	rt := route{"POST", "api.v1.payments.store", "/api/v1/payments"}
	e.add(group, offset+ms(latency), accessLine(env, rt, "", latency, 201, reqID, rng))
}

func withField(m map[string]any, k string, v any) map[string]any {
	out := maps.Clone(m)
	out[k] = v
	return out
}

func uuid(rng *rand.Rand) string {
	const hex = "0123456789abcdef"
	b := make([]byte, 36)
	for i := range b {
		switch i {
		case 8, 13, 18, 23:
			b[i] = '-'
		default:
			b[i] = hex[rng.IntN(len(hex))]
		}
	}
	return string(b)
}
