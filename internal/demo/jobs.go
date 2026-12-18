package demo

import (
	"maps"
	"math/rand/v2"
	"time"
)

// jobProfile is how one kind of Job behaves in the demo: shares of its
// runs, in percent, that fail on every attempt, fail once and are retried,
// or never log a finish (killed or timed out), and how slow it is.
type jobProfile struct {
	name                                 string
	failedPct, retriedPct, unfinishedPct int
	slowdown                             time.Duration
}

// The warehouse sync is the flaky, slow one, so the Jobs view has a clear
// worst offender.
var jobProfiles = []jobProfile{
	{name: "SyncOrderToWarehouse", failedPct: 15, retriedPct: 40, unfinishedPct: 10, slowdown: 3},
	{name: "SendOrderConfirmation", failedPct: 2, retriedPct: 10, unfinishedPct: 4, slowdown: 1},
	{name: "RecalculateCartTotals", failedPct: 0, retriedPct: 5, unfinishedPct: 4, slowdown: 1},
}

const retryBackoff = 10 * time.Second

// stuckJobAge is how long before now the demo's guaranteed stuck Job started:
// past the default stuck threshold, inside the default one-hour range.
const stuckJobAge = 40 * time.Minute

// stuckRequest is an order whose warehouse sync started and never finished,
// so every Environment has a stuck Job in the last hour.
func stuckRequest(rng *rand.Rand, env string, t time.Time) []Event {
	group := LogGroupName(env, "orders-api")
	rt := route{"POST", "api.v1.orders.store", "/api/v1/orders"}
	reqID := ulid(rng)
	client := clients[0]
	tenant := tenants[0]
	extra := map[string]any{"request_id": reqID, "tenantId": tenant, "clientId": client, "kind": "WEB"}
	ctx := map[string]any{"job": jobProfiles[0].name, "job_uuid": uuid(rng)}
	const latency = 240.0
	e := &emitter{t: t}
	e.add(group, 0, appLine(env, "DEBUG", "Received request with valid client credentials for client_id: "+client, map[string]any{}, extra))
	jobAttempt(rng, e, group, env, withKind(extra, "TASK"), ctx, ms(latency+300), jobProfiles[0].slowdown, "")
	e.add(group, ms(latency), accessLine(env, rt, "", latency, 201, reqID, rng))
	e.add(group, ms(latency+1), usageLine(env, client, tenant, latency, 201, reqID, rt, rng))
	return e.events
}

// queueJob writes the lifecycle of one queued Job, starting at offset from
// the Request: job.processing, a line while it runs, then job.processed or
// job.failed. A failed attempt is retried once with the same UUID; the
// retry fails too for failedPct of runs.
func queueJob(rng *rand.Rand, e *emitter, group, env string, extra map[string]any, offset time.Duration) {
	p := jobProfiles[rng.IntN(len(jobProfiles))]
	ctx := map[string]any{"job": p.name, "job_uuid": uuid(rng)}
	roll := rng.IntN(100)
	at := offset
	run := func(end string) time.Duration {
		return jobAttempt(rng, e, group, env, extra, ctx, at, p.slowdown, end)
	}
	switch {
	case roll < p.failedPct:
		at = run("job.failed") + retryBackoff
		run("job.failed")
	case roll < p.retriedPct:
		at = run("job.failed") + retryBackoff
		run("job.processed")
	case roll < p.retriedPct+p.unfinishedPct:
		run("")
	default:
		run("job.processed")
	}
}

// jobAttempt writes one attempt and returns when it ended. An empty end
// writes no finish line.
func jobAttempt(rng *rand.Rand, e *emitter, group, env string, extra, ctx map[string]any, at, slowdown time.Duration, end string) time.Duration {
	runtime := slowdown * time.Duration(200+rng.IntN(2800)) * time.Millisecond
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
