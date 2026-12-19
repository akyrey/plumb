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
	incidentException = `App\Exceptions\InventoryTimeoutException`
	incidentRoute     = "api.v1.products.index"
	incidentPattern   = "Inventory service timed out after <*> ms"
	stagingPattern    = "Feature flag checkout_v2 evaluated for tenant <*>"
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
// inventory service: a warning, then an unhandled exception and a 503.
func incidentRequest(rng *rand.Rand, t time.Time) []Event {
	app := apps[rng.IntN(len(apps))]
	group := LogGroupName(incidentEnv, app)
	rt := route{"GET", incidentRoute, "/api/v1/products"}
	reqID := ulid(rng)
	// The incident fails Requests: never the quiet Tenant's, which never fails (D55).
	failing := incidentTenants()
	tenant := failing[rng.IntN(len(failing))]
	client := clients[rng.IntN(len(clients))]
	extra := map[string]any{"request_id": reqID, "tenantId": tenant, "clientId": client, "kind": "WEB"}
	e := &emitter{t: t}
	waited := timeoutBaseMs + rng.IntN(timeoutJitterMs)
	e.add(group, ms(incidentLatency*0.9), appLine(incidentEnv, "WARNING", fmt.Sprintf("Inventory service timed out after %d ms", waited), map[string]any{}, extra))
	e.add(group, ms(incidentLatency*0.95), appLine(incidentEnv, "ERROR", "Unhandled exception",
		map[string]any{"exception": map[string]any{"class": incidentException, "message": "Inventory service did not answer", "code": 0, "file": "/app/src/Catalog/Inventory/Client.php:52"}}, extra))
	e.add(group, ms(incidentLatency), accessLine(incidentEnv, rt, "", incidentLatency, incidentStatus, reqID, rng))
	e.add(group, ms(incidentLatency+1), usageLine(incidentEnv, client, tenant, incidentLatency, incidentStatus, reqID, rt, rng))
	return e.events
}

// flagLine is staging's feature flag evaluation, logged outside any Request.
func flagLine(rng *rand.Rand, t time.Time) Event {
	app := apps[rng.IntN(len(apps))]
	tenant := tenants[rng.IntN(len(tenants))]
	e := &emitter{t: t}
	e.add(LogGroupName(flagEnv, app), 0, appLine(flagEnv, "INFO", fmt.Sprintf("Feature flag checkout_v2 evaluated for tenant %d", tenant), map[string]any{}, map[string]any{"kind": "TASK"}))
	return e.events[0]
}

// incidentTenants are the Tenants an incident Request may act for: all but the quiet one.
func incidentTenants() []int {
	out := make([]int, 0, len(tenants))
	for _, t := range tenants {
		if t != quietTenant {
			out = append(out, t)
		}
	}
	return out
}
