package demo

import (
	"fmt"
	"math/rand/v2"
	"time"
)

// The demo's differences for Compare (DECISIONS D54): production has an
// incident in its last hour that the hour before, the day before and
// staging don't have, and staging logs a feature flag production never does.
const (
	incidentException = "InventoryTimeoutError"
	incidentRoute     = "/v1/products"
	incidentPattern   = "Inventory service timed out after <*> ms"
	stagingPattern    = "Feature flag checkout_v2 evaluated for account <*>"
	// incidentRequests failing Requests are spread over incidentWindow.
	incidentRequests = 24
	incidentWindow   = 55 * time.Minute
	// stagingFlagEvery is how often staging logs its feature flag line.
	stagingFlagEvery = 10 * time.Minute
	incidentEnv      = "production"
	flagEnv          = "staging"
	incidentSeedSalt = 0x1dc1de47
	timeoutBaseMs    = 3000
	timeoutJitterMs  = 500
	incidentLatency  = 3100.0
	incidentStatus   = 503
)

// differences generates the incident and the staging-only lines. It draws
// from its own generator, so the rest of the demo data stays as it was.
func differences(now time.Time, days int, seed uint64) []Event {
	rng := newRand(seed ^ incidentSeedSalt)
	var out []Event
	step := incidentWindow / incidentRequests
	for i := range incidentRequests {
		t := now.Add(-incidentWindow + time.Duration(i)*step)
		out = append(out, incidentRequest(rng, t)...)
	}
	for t := now.Add(-time.Duration(days) * 24 * time.Hour); t.Before(now); t = t.Add(stagingFlagEvery) {
		out = append(out, flagLine(rng, t))
	}
	return out
}

// incidentRequest is a product listing that timed out waiting for the
// inventory service: a warning, then an unhandled error and a 503.
func incidentRequest(rng *rand.Rand, t time.Time) []Event {
	app := apps[rng.IntN(len(apps))]
	group := LogGroupName(incidentEnv, app)
	rt := route{"GET", incidentRoute, "/v1/products"}
	// The incident fails Requests: never the quiet Account's, which never fails (D55).
	failing := incidentAccounts()
	who := caller{reqID: ulid(rng), account: failing[rng.IntN(len(failing))], apiKey: apiKeys[rng.IntN(len(apiKeys))]}
	web := who.fields(webContext)
	e := &emitter{t: t}
	waited := timeoutBaseMs + rng.IntN(timeoutJitterMs)
	e.add(group, ms(incidentLatency*0.9), appLine("warn", "inventory", fmt.Sprintf("Inventory service timed out after %d ms", waited), web))
	e.add(group, ms(incidentLatency*0.95), appLine("error", "http", "unhandled error",
		withField(web, "error", errorField(incidentException, "inventory service did not answer"))))
	e.add(group, ms(incidentLatency), accessLine(rt, who, incidentLatency, incidentStatus, rng))
	e.add(group, ms(incidentLatency+1), gatewayLine(rt, who, incidentLatency, incidentStatus, rng))
	return e.events
}

// flagLine is staging's feature flag evaluation, logged outside any Request.
func flagLine(rng *rand.Rand, t time.Time) Event {
	app := apps[rng.IntN(len(apps))]
	account := accounts[rng.IntN(len(accounts))]
	e := &emitter{t: t}
	e.add(LogGroupName(flagEnv, app), 0, appLine("info", "flags", fmt.Sprintf("Feature flag checkout_v2 evaluated for account %d", account), caller{}.fields(taskContext)))
	return e.events[0]
}

// incidentAccounts are the Accounts an incident Request may act for: all but the quiet one.
func incidentAccounts() []int {
	out := make([]int, 0, len(accounts))
	for _, a := range accounts {
		if a != quietAccount {
			out = append(out, a)
		}
	}
	return out
}
