package demo

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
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
		out = append(out, request(rng, LogGroupName(env, app), env, t)...)
	}
	return out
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

// request generates the access, usage and application entries of one Request.
func request(rng *rand.Rand, group, env string, t time.Time) []Event {
	rt := routes[rng.IntN(len(routes))]
	reqID := ulid(rng)
	tenant := tenants[rng.IntN(len(tenants))]
	client := clients[rng.IntN(len(clients))]
	user := userIDs[rng.IntN(len(userIDs))]
	status := 200
	switch roll := rng.IntN(100); {
	case roll < 4:
		status = 500
	case roll < 6 && rt.name == "api.v1.cart.items.store":
		status = 503
	case roll < 12:
		status = 422
	case roll < 15:
		status = 404
	}
	latency := 20 + rng.Float64()*180
	if rt.name == "api.v1.orders.store" {
		latency *= 4
	}
	events := []Event{}
	add := func(offset time.Duration, v any) {
		events = append(events, Event{LogGroup: group, Time: t.Add(offset), Message: mustJSON(v)})
	}
	extra := map[string]any{"request_id": reqID, "tenantId": tenant, "clientId": client, "kind": "WEB"}
	if user != "" {
		extra["userId"] = user
	}
	add(0, map[string]any{
		"message": fmt.Sprintf("Received request with valid client credentials for client_id: %s. [%s] %s", client, rt.method, rt.path),
		"context": map[string]any{}, "level": 100, "level_name": "DEBUG", "channel": env,
		"datetime": t.Format(time.RFC3339Nano), "extra": extra,
	})
	if status >= 500 {
		cls := failures[rng.IntN(len(failures))]
		add(time.Duration(latency*0.8)*time.Millisecond, map[string]any{
			"message": "Unhandled exception", "level": 400, "level_name": "ERROR", "channel": env,
			"context":  map[string]any{"exception": map[string]any{"class": cls, "message": "Something went wrong", "code": 0, "file": "/app/src/Order/Services/Checkout.php:88"}},
			"datetime": t.Format(time.RFC3339Nano), "extra": extra,
		})
	} else if rt.method == "POST" {
		add(time.Duration(latency*0.5)*time.Millisecond, map[string]any{
			"message": "cart.item.added", "level": 100, "level_name": "DEBUG", "channel": env,
			"context":  map[string]any{"cart_item_id": 296000 + rng.IntN(999), "tag_count": 1},
			"datetime": t.Format(time.RFC3339Nano), "extra": extra,
		})
		task := map[string]any{}
		for k, v := range extra {
			task[k] = v
		}
		task["kind"] = "TASK"
		add(time.Duration(latency+400)*time.Millisecond, map[string]any{
			"message": "job.processed", "level": 200, "level_name": "INFO", "channel": env,
			"context": map[string]any{"job": "SyncOrderToWarehouse"}, "datetime": t.Format(time.RFC3339Nano), "extra": task,
		})
	}
	add(time.Duration(latency)*time.Millisecond, map[string]any{
		"level": "info", "ts": float64(t.UnixNano()) / 1e9, "logger": "http.log.access.log0", "msg": "handled request",
		"request": map[string]any{"remote_ip": "10.0.0.12", "proto": "HTTP/1.1", "method": rt.method, "host": "orders-api." + env + ".example.internal:8080", "uri": rt.path + "?include=products", "headers": map[string]any{"User-Agent": []string{"node"}}},
		"user_id": user, "duration": latency / 1000, "size": 1000 + rng.IntN(60000), "status": status,
		"resp_headers": map[string]any{"X-Request-Id": []string{reqID}, "Content-Type": []string{"application/json"}},
	})
	serverErr, clientErr := 0, 0
	if status >= 500 {
		serverErr = 1
	} else if status >= 400 {
		clientErr = 1
	}
	add(time.Duration(latency+1)*time.Millisecond, map[string]any{
		"Environment": env, "ClientId": client, "TenantId": fmt.Sprint(tenant), "Requests": 1, "Latency": latency,
		"ClientErrors": clientErr, "ServerErrors": serverErr, "ResponseBytes": 1000 + rng.IntN(60000),
		"type": "api_usage", "requestId": reqID, "method": rt.method, "route": rt.name, "status": status, "tenantHeader": nil,
	})
	return events
}

func newRand(seed uint64) *rand.Rand {
	return rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
}
