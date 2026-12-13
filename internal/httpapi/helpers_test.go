package httpapi

import (
	"net/url"
	"strconv"

	"github.com/akyrey/plumb/internal/insights"
)

func urlEscape(s string) string { return url.QueryEscape(s) }

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func toRows(in []map[string]string) []insights.Row {
	out := make([]insights.Row, len(in))
	for i, r := range in {
		out[i] = r
	}
	return out
}
