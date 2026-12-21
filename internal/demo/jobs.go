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
	rt := route{"POST", "/v1/orders", "/v1/orders"}
	who := caller{reqID: ulid(rng), account: accounts[0], apiKey: apiKeys[0]}
	job := jobField(uuid(rng), jobProfiles[0].name)
	const latency = 240.0
	e := &emitter{t: t}
	e.add(group, 0, appLine("debug", "http", "POST /v1/orders accepted for API key "+who.apiKey, who.fields(webContext)))
	jobAttempt(rng, e, group, who.fields(taskContext), job, ms(latency+300), jobProfiles[0].slowdown, "")
	e.add(group, ms(latency), accessLine(rt, who, latency, 201, rng))
	e.add(group, ms(latency+1), gatewayLine(rt, who, latency, 201, rng))
	return e.events
}

// Messages of a Job's lifecycle lines, as plumb.yaml's timeline.jobs matches them.
const (
	jobStarted   = "job.started"
	jobCompleted = "job.completed"
	jobFailed    = "job.failed"
)

func jobField(id, name string) map[string]any {
	return map[string]any{"id": id, "name": name}
}

// queueJob writes the lifecycle of one background Job, starting at offset
// from the Request: job.started, a line while it runs, then job.completed or
// job.failed. A failed attempt is retried once with the same id; the retry
// fails too for failedPct of runs.
func queueJob(rng *rand.Rand, e *emitter, group string, fields map[string]any, offset time.Duration) {
	p := jobProfiles[rng.IntN(len(jobProfiles))]
	job := jobField(uuid(rng), p.name)
	roll := rng.IntN(100)
	at := offset
	run := func(end string) time.Duration {
		return jobAttempt(rng, e, group, fields, job, at, p.slowdown, end)
	}
	switch {
	case roll < p.failedPct:
		at = run(jobFailed) + retryBackoff
		run(jobFailed)
	case roll < p.retriedPct:
		at = run(jobFailed) + retryBackoff
		run(jobCompleted)
	case roll < p.retriedPct+p.unfinishedPct:
		run("")
	default:
		run(jobCompleted)
	}
}

// jobAttempt writes one attempt and returns when it ended. An empty end
// writes no finish line.
func jobAttempt(rng *rand.Rand, e *emitter, group string, fields, job map[string]any, at, slowdown time.Duration, end string) time.Duration {
	runtime := slowdown * time.Duration(200+rng.IntN(2800)) * time.Millisecond
	base := withField(fields, "job", job)
	e.add(group, at, appLine("info", "worker", jobStarted, base))
	e.add(group, at+runtime/2, appLine("debug", "worker", "warehouse payload built", withField(base, "lines", 1+rng.IntN(20))))
	switch end {
	case jobFailed:
		e.add(group, at+runtime, appLine("error", "worker", end, withField(base, "error", errorField("ConnectionTimeoutError", "warehouse API did not answer within 10s"))))
	case jobCompleted:
		e.add(group, at+runtime, appLine("info", "worker", end, base))
	}
	return at + runtime
}

// callPayments writes what payments-api logs when the Request calls it with
// the same request id, so the Request spans two Apps.
func callPayments(rng *rand.Rand, e *emitter, env string, who caller, offset time.Duration) {
	group := LogGroupName(env, "payments-api")
	latency := 30 + rng.Float64()*120
	e.add(group, offset, appLine("info", "payments", "payment authorised", withField(who.fields(webContext), "amount", 1000+rng.IntN(9000))))
	rt := route{"POST", "/v1/payments", "/v1/payments"}
	e.add(group, offset+ms(latency), accessLine(rt, who, latency, 201, rng))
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
