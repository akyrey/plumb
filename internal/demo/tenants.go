package demo

import "strconv"

// Tenants that make profiles (D55) worth comparing in the demo: the noisy
// one sends a third of the traffic and fails often, the quiet one sends
// little, never fails, and only through one Integrator.
const (
	noisyTenant = 35
	quietTenant = 48
	// quietClient is the only Integrator acting for the quiet Tenant.
	quietClient = 2
	// sloppyClient sends more invalid Requests (4xx) than the others.
	sloppyClient = 1
)

// NoisyTenant and QuietTenant are the two Tenants as profile values.
var (
	NoisyTenant = strconv.Itoa(noisyTenant)
	QuietTenant = strconv.Itoa(quietTenant)
)

// Shares of Requests, in permille, the noisy Tenant's extra server errors
// and the sloppy Integrator's extra client errors take from the top of the
// status roll (which is otherwise 200 for every Endpoint).
const (
	noisyServerErr  = 200
	sloppyClientErr = 60
)

// tenantWeights is how often each Tenant (same order as tenants) sends a Request.
var tenantWeights = []int{20, 20, 20, 35, 5}

// pickTenant maps a roll in [0, sum of tenantWeights) to a Tenant.
func pickTenant(roll int) int {
	for i, w := range tenantWeights {
		if roll < w {
			return tenants[i]
		}
		roll -= w
	}
	return tenants[len(tenants)-1]
}

func totalTenantWeight() int {
	n := 0
	for _, w := range tenantWeights {
		n += w
	}
	return n
}

// requestStatus is the Endpoint's status for roll, adjusted for the Tenant
// and the Integrator: no extra draws, so the rest of the demo stays as it
// was. The noisy Tenant fails on reads only, so writes still queue the Jobs
// the Jobs explorer shows.
func requestStatus(p profile, roll, tenant, client int, write bool) int {
	status := p.status(roll)
	switch {
	case tenant == quietTenant:
		if status >= serverErrorStatus {
			return okStatus
		}
	case tenant == noisyTenant && !write && status == okStatus && roll >= permille-noisyServerErr:
		return p.serverStatus
	case client == sloppyClient && status == okStatus && roll >= permille-noisyServerErr-sloppyClientErr:
		return p.clientStatus
	}
	return status
}

const (
	okStatus          = 200
	serverErrorStatus = 500
)
