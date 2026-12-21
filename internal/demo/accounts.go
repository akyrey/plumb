package demo

import "strconv"

// Accounts that make profiles (D55) worth comparing in the demo: the noisy
// one sends a third of the traffic and fails often, the quiet one sends
// little, never fails, and only through one API key.
const (
	noisyAccount = 35
	quietAccount = 48
	// quietKey is the only API key calling for the quiet Account.
	quietKey = 2
	// sloppyKey sends more invalid Requests (4xx) than the others.
	sloppyKey = 1
)

// NoisyAccount and QuietAccount are the two Accounts as profile values.
var (
	NoisyAccount = strconv.Itoa(noisyAccount)
	QuietAccount = strconv.Itoa(quietAccount)
)

// Shares of Requests, in permille, the noisy Account's extra server errors
// and the sloppy API key's extra client errors take from the top of the
// status roll (which is otherwise 200 for every Endpoint).
const (
	noisyServerErr = 200
	sloppyKeyErr   = 60
)

// accountWeights is how often each Account (same order as accounts) sends a Request.
var accountWeights = []int{20, 20, 20, 35, 5}

// pickAccount maps a roll in [0, sum of accountWeights) to an Account.
func pickAccount(roll int) int {
	for i, w := range accountWeights {
		if roll < w {
			return accounts[i]
		}
		roll -= w
	}
	return accounts[len(accounts)-1]
}

func totalAccountWeight() int {
	n := 0
	for _, w := range accountWeights {
		n += w
	}
	return n
}

// requestStatus is the Endpoint's status for roll, adjusted for the Account
// and the API key: no extra draws, so the rest of the demo stays as it was.
// The noisy Account fails on reads only, so writes still queue the Jobs the
// Jobs explorer shows.
func requestStatus(p profile, roll, account, key int, write bool) int {
	status := p.status(roll)
	switch {
	case account == quietAccount:
		if status >= serverErrorStatus {
			return okStatus
		}
	case account == noisyAccount && !write && status == okStatus && roll >= permille-noisyServerErr:
		return p.serverStatus
	case key == sloppyKey && status == okStatus && roll >= permille-noisyServerErr-sloppyKeyErr:
		return p.clientStatus
	}
	return status
}

const (
	okStatus          = 200
	serverErrorStatus = 500
)
