package demo

import (
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"time"
)

// Event is one generated log event in a log group.
type Event struct {
	LogGroup string
	Time     time.Time
	Message  string
}

var (
	apps     = []string{"orders-api", "payments-api", "auth-api"}
	envs     = []string{"staging", "production"}
	tenants  = []int{1, 7, 12, 35, 48}
	clients  = []string{"01hzx0demo0client0000000a1", "01hzx0demo0client0000000b2", "01hzx0demo0client0000000c3"}
	userIDs  = []string{"", "u-1001", "u-1002", "u-2040", "u-3333"}
	routes   = []route{{"GET", "api.v1.categories.index", "/api/v1/categories"}, {"GET", "api.v1.account.show", "/api/v1/account"}, {"POST", "api.v1.cart.items.store", "/api/v1/cart/items"}, {"GET", "api.v1.products.index", "/api/v1/products"}, {"POST", "api.v1.orders.store", "/api/v1/orders"}, {"DELETE", "api.v1.cart.items.destroy", "/api/v1/cart/items/42"}}
	failures = []string{`Illuminate\Database\QueryException`, `App\Exceptions\PaymentDeclinedException`, `Symfony\Component\HttpKernel\Exception\HttpException`}
)

type route struct{ method, name, path string }

// LogGroupName returns the demo log group for env and app.
func LogGroupName(env, app string) string {
	return fmt.Sprintf("/%s/services/%s", env, app)
}

// Generate builds a deterministic set of events for the last `days`, with
// more traffic in recent hours, ending at now.
func Generate(now time.Time, days int, seed uint64) []Event {
	rng := newRand(seed)
	var out []Event
	start := now.Add(-time.Duration(days) * 24 * time.Hour)
	for t := start; t.Before(now); {
		recent := now.Sub(t) < 6*time.Hour
		gap := time.Duration(rng.IntN(240)+30) * time.Second
		if recent {
			gap = time.Duration(rng.IntN(40)+5) * time.Second
		}
		t = t.Add(gap)
		if !t.Before(now) {
			break
		}
		env := envs[rng.IntN(len(envs))]
		app := apps[rng.IntN(len(apps))]
		out = append(out, request(rng, env, app, t)...)
	}
	for _, env := range envs {
		out = append(out, stuckRequest(rng, env, now.Add(-stuckJobAge))...)
	}
	// Jobs queued just before now would finish after it: keep them running.
	return slices.DeleteFunc(out, func(ev Event) bool { return ev.Time.After(now) })
}

func ulid(rng *rand.Rand) string {
	const alphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	b := make([]byte, 26)
	for i := range b {
		b[i] = alphabet[rng.IntN(len(alphabet))]
	}
	return "01M9" + string(b[4:])
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// emitter collects the events of one Request, which may span log groups.
type emitter struct {
	t      time.Time
	events []Event
}

// add records one entry at offset from the Request's start, stamping it with
// its own time the way each producer does (Monolog datetime, Caddy ts).
func (e *emitter) add(group string, offset time.Duration, v map[string]any) {
	at := e.t.Add(offset)
	entry := maps.Clone(v)
	if _, ok := entry["level_name"]; ok {
		entry["datetime"] = at.Format(time.RFC3339Nano)
	} else if _, ok := entry["logger"]; ok {
		entry["ts"] = float64(at.UnixNano()) / 1e9
	}
	e.events = append(e.events, Event{LogGroup: group, Time: at, Message: mustJSON(entry)})
}

// request generates the access, usage and application entries of one
// Request, plus its queued Job and its call to a second App, if any.
func request(rng *rand.Rand, env, app string, t time.Time) []Event {
	group := LogGroupName(env, app)
	rt := routes[rng.IntN(len(routes))]
	reqID := ulid(rng)
	tenant := tenants[rng.IntN(len(tenants))]
	client := clients[rng.IntN(len(clients))]
	user := userIDs[rng.IntN(len(userIDs))]
	status := pickStatus(rng, rt)
	latency := 20 + rng.Float64()*180
	if rt.name == "api.v1.orders.store" {
		latency *= 4
	}
	e := &emitter{t: t}
	extra := map[string]any{"request_id": reqID, "tenantId": tenant, "clientId": client, "kind": "WEB"}
	if user != "" {
		extra["userId"] = user
	}
	e.add(group, 0, appLine(env, "DEBUG", fmt.Sprintf("Received request with valid client credentials for client_id: %s. [%s] %s", client, rt.method, rt.path), map[string]any{}, extra))
	if status >= 500 {
		cls := failures[rng.IntN(len(failures))]
		e.add(group, ms(latency*0.8), appLine(env, "ERROR", "Unhandled exception",
			map[string]any{"exception": map[string]any{"class": cls, "message": "Something went wrong", "code": 0, "file": "/app/src/Order/Services/Checkout.php:88"}}, extra))
	} else if rt.method == "POST" {
		e.add(group, ms(latency*0.5), appLine(env, "DEBUG", "cart.item.added", map[string]any{"cart_item_id": 296000 + rng.IntN(999), "tag_count": 1}, extra))
		task := withKind(extra, "TASK")
		queueJob(rng, e, group, env, task, ms(latency+300))
		if rng.IntN(2) == 0 {
			queueJob(rng, e, group, env, task, ms(latency+800))
		}
	}
	if rt.name == "api.v1.orders.store" && app != "payments-api" {
		callPayments(rng, e, env, reqID, ms(latency*0.3), extra)
	}
	e.add(group, ms(latency), accessLine(env, rt, user, latency, status, reqID, rng))
	e.add(group, ms(latency+1), usageLine(env, client, tenant, latency, status, reqID, rt, rng))
	return e.events
}

func pickStatus(rng *rand.Rand, rt route) int {
	switch roll := rng.IntN(100); {
	case roll < 4:
		return 500
	case roll < 6 && rt.name == "api.v1.cart.items.store":
		return 503
	case roll < 12:
		return 422
	case roll < 15:
		return 404
	}
	return 200
}

func ms(v float64) time.Duration {
	return time.Duration(v * float64(time.Millisecond))
}

var levels = map[string]int{"DEBUG": 100, "INFO": 200, "WARNING": 300, "ERROR": 400}

// appLine is a Laravel (Monolog) Application entry.
func appLine(env, level, message string, context, extra map[string]any) map[string]any {
	return map[string]any{
		"message": message, "level": levels[level], "level_name": level, "channel": env,
		"context": context, "extra": extra,
	}
}

func withKind(extra map[string]any, kind string) map[string]any {
	return withField(extra, "kind", kind)
}

func accessLine(env string, rt route, user string, latency float64, status int, reqID string, rng *rand.Rand) map[string]any {
	return map[string]any{
		"level": "info", "logger": "http.log.access.log0", "msg": "handled request",
		"request": map[string]any{"remote_ip": "10.0.0.12", "proto": "HTTP/1.1", "method": rt.method, "host": "orders-api." + env + ".example.internal:8080", "uri": rt.path + "?include=products", "headers": map[string]any{"User-Agent": []string{"node"}}},
		"user_id": user, "duration": latency / 1000, "size": 1000 + rng.IntN(60000), "status": status,
		"resp_headers": map[string]any{"X-Request-Id": []string{reqID}, "Content-Type": []string{"application/json"}},
	}
}

func usageLine(env, client string, tenant int, latency float64, status int, reqID string, rt route, rng *rand.Rand) map[string]any {
	serverErr, clientErr := 0, 0
	if status >= 500 {
		serverErr = 1
	} else if status >= 400 {
		clientErr = 1
	}
	return map[string]any{
		"Environment": env, "ClientId": client, "TenantId": fmt.Sprint(tenant), "Requests": 1, "Latency": latency,
		"ClientErrors": clientErr, "ServerErrors": serverErr, "ResponseBytes": 1000 + rng.IntN(60000),
		"type": "api_usage", "requestId": reqID, "method": rt.method, "route": rt.name, "status": status, "tenantHeader": nil,
	}
}

func newRand(seed uint64) *rand.Rand {
	return rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
}
