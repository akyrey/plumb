package demo

import "math"

// permille is the scale of the error shares in a profile.
const permille = 1000

// tailExponent shapes latency: most Requests sit near the base, a few
// percent reach into the tail, so p99 is far above p50 on slow Endpoints.
const tailExponent = 8

// profile is how one Endpoint behaves in the demo, so the Endpoint health
// board has healthy, slow and failing rows to show.
type profile struct {
	baseMs, jitterMs, tailMs float64
	// Shares of Requests, in permille, answered with serverStatus or clientStatus.
	serverErr, clientErr       int
	serverStatus, clientStatus int
}

var profiles = map[string]profile{
	"api.v1.categories.index":   {baseMs: 20, jitterMs: 40, tailMs: 120, serverErr: 2, clientErr: 10, serverStatus: 500, clientStatus: 404},
	"api.v1.account.show":       {baseMs: 30, jitterMs: 60, tailMs: 300, serverErr: 5, clientErr: 180, serverStatus: 500, clientStatus: 401},
	"api.v1.cart.items.store":   {baseMs: 60, jitterMs: 120, tailMs: 400, serverErr: 200, clientErr: 80, serverStatus: 503, clientStatus: 422},
	"api.v1.products.index":     {baseMs: 80, jitterMs: 150, tailMs: 2500, serverErr: 5, clientErr: 20, serverStatus: 500, clientStatus: 404},
	"api.v1.orders.store":       {baseMs: 250, jitterMs: 400, tailMs: 3000, serverErr: 80, clientErr: 60, serverStatus: 500, clientStatus: 422},
	"api.v1.cart.items.destroy": {baseMs: 15, jitterMs: 30, tailMs: 60, serverErr: 0, clientErr: 30, serverStatus: 500, clientStatus: 404},
}

// status picks the response status from a roll in [0, permille).
func (p profile) status(roll int) int {
	switch {
	case roll < p.serverErr:
		return p.serverStatus
	case roll < p.serverErr+p.clientErr:
		return p.clientStatus
	}
	return 200
}

// latency maps f in [0, 1) to milliseconds with a long tail.
func (p profile) latency(f float64) float64 {
	return p.baseMs + f*p.jitterMs + math.Pow(f, tailExponent)*p.tailMs
}
