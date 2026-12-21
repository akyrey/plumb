package demo

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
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
	accounts = []int{1, 7, 12, 35, 48}
	apiKeys  = []string{"k3x9demo01", "k3x9demo02", "k3x9demo03"}
	userIDs  = []string{"", "u-1001", "u-1002", "u-2040", "u-3333"}
	routes   = []route{{"GET", "/v1/categories", "/v1/categories"}, {"GET", "/v1/account", "/v1/account"}, {"POST", "/v1/cart/items", "/v1/cart/items"}, {"GET", "/v1/products", "/v1/products"}, {"POST", "/v1/orders", "/v1/orders"}, {"DELETE", "/v1/cart/items/{itemId}", "/v1/cart/items/42"}}
	failures = []string{"QueryTimeoutError", "PaymentDeclinedError", "UpstreamUnavailableError"}
)

// route is an API Gateway resource: its method, resource path (the route
// template) and a concrete path a client calls.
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
	out = append(out, differences(now, days, seed)...)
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

// Formats of the timestamps each producer writes into its own entries.
const (
	// apiGatewayTime is $context.requestTime (CLF).
	apiGatewayTime = "02/Jan/2006:15:04:05 -0700"
)

// add records one entry at offset from the Request's start, stamping it with
// its own time the way each producer does (application timestamp, nginx
// $time_iso8601, API Gateway $context.requestTime).
func (e *emitter) add(group string, offset time.Duration, v map[string]any) {
	at := e.t.Add(offset)
	entry := maps.Clone(v)
	switch {
	case entry["logger"] != nil:
		entry["timestamp"] = at.Format(time.RFC3339Nano)
	case entry["remote_addr"] != nil:
		entry["time_iso8601"] = at.Format(time.RFC3339)
	case entry["resourcePath"] != nil:
		entry["requestTime"] = at.Format(apiGatewayTime)
	}
	e.events = append(e.events, Event{LogGroup: group, Time: at, Message: mustJSON(entry)})
}

// caller is who a Request acts for: the fields every application entry of
// the Request carries.
type caller struct {
	reqID   string
	account int
	apiKey  string
	user    string
}

// fields are the request-scoped fields of an application entry.
func (c caller) fields(execContext string) map[string]any {
	out := map[string]any{"context": execContext}
	if c.reqID != "" {
		out["request_id"] = c.reqID
		out["account_id"] = c.account
		out["api_key_id"] = c.apiKey
	}
	if c.user != "" {
		out["user_id"] = c.user
	}
	return out
}

// request generates the access, gateway and application entries of one
// Request, plus its background Jobs and its call to a second App, if any.
func request(rng *rand.Rand, env, app string, t time.Time) []Event {
	group := LogGroupName(env, app)
	rt := routes[rng.IntN(len(routes))]
	account := pickAccount(rng.IntN(totalAccountWeight()))
	keyIdx := rng.IntN(len(apiKeys))
	if account == quietAccount {
		keyIdx = quietKey
	}
	who := caller{reqID: ulid(rng), account: account, apiKey: apiKeys[keyIdx], user: userIDs[rng.IntN(len(userIDs))]}
	prof := profiles[rt.name]
	status := requestStatus(prof, rng.IntN(permille), account, keyIdx, rt.method != "GET")
	latency := prof.latency(rng.Float64())
	e := &emitter{t: t}
	web := who.fields(webContext)
	e.add(group, 0, appLine("debug", "http", fmt.Sprintf("%s %s accepted for API key %s", rt.method, rt.path, who.apiKey), web))
	if status >= serverErrorStatus {
		e.add(group, ms(latency*0.8), appLine("error", "http", "unhandled error",
			withField(web, "error", errorField(failures[rng.IntN(len(failures))], "something went wrong"))))
	} else if rt.method == "POST" {
		e.add(group, ms(latency*0.5), appLine("debug", "cart", "cart item added", withField(web, "cart_item_id", 296000+rng.IntN(999))))
		task := who.fields(taskContext)
		queueJob(rng, e, group, task, ms(latency+300))
		if rng.IntN(2) == 0 {
			queueJob(rng, e, group, task, ms(latency+800))
		}
	}
	if rt.name == "/v1/orders" && app != "payments-api" {
		callPayments(rng, e, env, who, ms(latency*0.3))
	}
	e.add(group, ms(latency), accessLine(rt, who, latency, status, rng))
	e.add(group, ms(latency+1), gatewayLine(rt, who, latency, status, rng))
	return e.events
}

func ms(v float64) time.Duration {
	return time.Duration(v * float64(time.Millisecond))
}

// Execution Contexts of application entries: an HTTP request or a background task.
const (
	webContext  = "WEB"
	taskContext = "TASK"
)

// appLine is a structured JSON application entry.
func appLine(level, logger, message string, fields map[string]any) map[string]any {
	out := maps.Clone(fields)
	out["level"] = level
	out["logger"] = "app." + logger
	out["message"] = message
	return out
}

func errorField(errType, message string) map[string]any {
	return map[string]any{"type": errType, "message": message}
}

// accessLine is an nginx access log entry (JSON log_format).
func accessLine(rt route, who caller, latency float64, status int, rng *rand.Rand) map[string]any {
	return map[string]any{
		"log_type": "access", "remote_addr": "10.0.0.12", "remote_user": who.user, "request_id": who.reqID,
		"request_method": rt.method, "request_uri": rt.path + "?include=products", "server_protocol": "HTTP/1.1",
		"status": status, "body_bytes_sent": 1000 + rng.IntN(60000), "request_time": latency / 1000,
		"upstream_response_time": latency / 1000, "http_user_agent": "example-client/2.1",
	}
}

// gatewayLine is an Amazon API Gateway access log entry (JSON, $context variables).
func gatewayLine(rt route, who caller, latency float64, status int, rng *rand.Rand) map[string]any {
	return map[string]any{
		"requestId": who.reqID, "ip": "203.0.113.24", "httpMethod": rt.method, "resourcePath": rt.name,
		"path": rt.path, "protocol": "HTTP/1.1", "status": status, "responseLength": 1000 + rng.IntN(60000),
		"responseLatency": latency, "integrationLatency": math.Max(latency-2, 0),
		"apiKeyId": who.apiKey, "accountId": fmt.Sprint(who.account),
	}
}

func newRand(seed uint64) *rand.Rand {
	return rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
}
