package query

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/akyrey/plumb/internal/config"
	"github.com/akyrey/plumb/internal/fields"
)

// MaxProfileExceptions is how many exception classes a profile lists.
const MaxProfileExceptions = 20

var errNoProfiles = errors.New("no profiles: add a board or a profiles section to plumb.yaml (see docs/DECISIONS.md D55)")

// Profile returns a profile's main query (D55): Requests, errors and server
// errors of one profiled value (an account, an API key), per Endpoint and per value of every
// other profiled field, from the profile's Log Source. One query gives the
// totals, the top Endpoints and the counterparts; the browser adds them up.
func (c *Compiler) Profile(in Input) (string, error) {
	p, err := c.profileOf(in)
	if err != nil {
		return "", err
	}
	cmds, err := c.contextCommands(Input{Sources: []string{p.Source}, Filters: in.Filters})
	if err != nil {
		return "", err
	}
	named, groups, err := c.requestFields(p.Source, true)
	if err != nil {
		return "", err
	}
	for _, other := range p.Fields {
		if other == in.Profile {
			continue
		}
		expr, err := c.namedPath(other, p.Source)
		if err != nil {
			return "", err
		}
		if expr != "" {
			named = append(named, expr)
		}
		groups = append(groups, other)
	}
	cmds = append(cmds,
		"fields "+strings.Join(named, ", "),
		fmt.Sprintf("stats %s by %s", profileCounts(), strings.Join(groups, ", ")),
		fmt.Sprintf("sort %s desc", BoardRequests),
	)
	return JoinPipeline(cmds), nil
}

// ProfileTrend returns a profile's Requests, errors and server errors in
// buckets of bin.
func (c *Compiler) ProfileTrend(in Input, bin time.Duration) (string, error) {
	p, err := c.profileOf(in)
	if err != nil {
		return "", err
	}
	cmds, err := c.contextCommands(Input{Sources: []string{p.Source}, Filters: in.Filters})
	if err != nil {
		return "", err
	}
	named, _, err := c.requestFields(p.Source, false)
	if err != nil {
		return "", err
	}
	cmds = append(cmds,
		"fields "+strings.Join(named, ", "),
		fmt.Sprintf("stats %s by bin(%s)", profileCounts(), FormatBin(bin)),
	)
	return JoinPipeline(cmds), nil
}

// ProfileExceptions returns a profile's exceptions per class (the
// exception_class Canonical Field), most frequent first, with when each was
// last seen, from every Log Source where both fields have a path.
func (c *Compiler) ProfileExceptions(in Input) (string, error) {
	if _, err := c.profileOf(in); err != nil {
		return "", err
	}
	sources := c.cfg.ExceptionSources(in.Profile)
	if len(sources) == 0 {
		return "", fmt.Errorf("no Log Source has both the %s and the %s Canonical Fields", config.ExceptionClassField, in.Profile)
	}
	cmds, err := c.contextCommands(Input{Sources: sources, Filters: in.Filters})
	if err != nil {
		return "", err
	}
	paths := c.fields.Paths(config.ExceptionClassField, sources)
	cmds = append(cmds,
		fmt.Sprintf("fields %s as %s", coalesce(paths), config.ExceptionClassField),
		fmt.Sprintf("filter ispresent(%s)", config.ExceptionClassField),
		fmt.Sprintf("stats count(*) as %s, max(@timestamp) as %s by %s", CountAlias, LastSeenAlias, config.ExceptionClassField),
		fmt.Sprintf("sort %s desc", CountAlias),
		fmt.Sprintf("limit %d", MaxProfileExceptions),
	)
	return JoinPipeline(cmds), nil
}

func profileCounts() string {
	return fmt.Sprintf("count(*) as %s, sum(%s >= %d) as %s, sum(%s >= %d) as %s",
		BoardRequests, boardStatusAlias, clientErrorStatus, BoardErrors, boardStatusAlias, serverErrorStatus, BoardServerErrors)
}

// profileOf checks that in profiles one value of a profiled field and
// returns the profiles.
func (c *Compiler) profileOf(in Input) (*config.Profiles, error) {
	p := c.cfg.EffectiveProfiles()
	if p == nil {
		return nil, errNoProfiles
	}
	if !slices.Contains(p.Fields, in.Profile) {
		return nil, fmt.Errorf("no profile for %q: profiles are for %s", in.Profile, strings.Join(p.Fields, ", "))
	}
	hasValue := slices.ContainsFunc(in.Filters, func(f fields.Filter) bool {
		return f.Field == in.Profile && f.Op == fields.OpEq && len(f.Values) == 1
	})
	if !hasValue {
		label := c.cfg.CanonicalFields[in.Profile].Label
		if label == "" {
			label = in.Profile
		}
		return nil, fmt.Errorf("a profile needs one %s value to filter on", label)
	}
	return p, nil
}
