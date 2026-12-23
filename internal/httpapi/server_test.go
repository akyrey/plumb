package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatchlogs/types"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/aws/smithy-go"

	"github.com/akyrey/plumb/internal/configsource"
	"github.com/akyrey/plumb/internal/insights"
	"github.com/akyrey/plumb/internal/livetail"
	"github.com/akyrey/plumb/internal/personal"
)

const testToken = "secret-token"

type fakeLogs struct {
	mu      sync.Mutex
	started []string
	limits  []int32
	rows    [][]types.ResultField
}

func (f *fakeLogs) DescribeLogGroups(context.Context, *cloudwatchlogs.DescribeLogGroupsInput, ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.DescribeLogGroupsOutput, error) {
	var groups []types.LogGroup
	for _, n := range []string{"/production/services/orders-api", "/production/services/payments-api", "/staging/services/orders-api"} {
		groups = append(groups, types.LogGroup{LogGroupName: aws.String(n), LogGroupArn: aws.String("arn:aws:logs:eu-west-1:1:log-group:" + n)})
	}
	return &cloudwatchlogs.DescribeLogGroupsOutput{LogGroups: groups}, nil
}

func (f *fakeLogs) StartQuery(_ context.Context, in *cloudwatchlogs.StartQueryInput, _ ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.StartQueryOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.started = append(f.started, aws.ToString(in.QueryString))
	f.limits = append(f.limits, aws.ToInt32(in.Limit))
	return &cloudwatchlogs.StartQueryOutput{QueryId: aws.String("q-1")}, nil
}

func (f *fakeLogs) GetQueryResults(context.Context, *cloudwatchlogs.GetQueryResultsInput, ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.GetQueryResultsOutput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return &cloudwatchlogs.GetQueryResultsOutput{Status: types.QueryStatusComplete, Results: f.rows}, nil
}

func (f *fakeLogs) StopQuery(context.Context, *cloudwatchlogs.StopQueryInput, ...func(*cloudwatchlogs.Options)) (*cloudwatchlogs.StopQueryOutput, error) {
	return &cloudwatchlogs.StopQueryOutput{}, nil
}

type fakeSTS struct{ err error }

func (f fakeSTS) GetCallerIdentity(context.Context, *sts.GetCallerIdentityInput, ...func(*sts.Options)) (*sts.GetCallerIdentityOutput, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &sts.GetCallerIdentityOutput{Account: aws.String("123456789012"), Arn: aws.String("arn:aws:sts::123456789012:assumed-role/dev/me")}, nil
}

type fakeTail struct {
	gotPattern string
	gotARNs    []string
}

func (f *fakeTail) Tail(_ context.Context, arns []string, pattern string, deliver func(livetail.Batch)) error {
	f.gotPattern, f.gotARNs = pattern, arns
	deliver(livetail.Batch{Events: []livetail.Event{{Timestamp: 1, Message: `{"logger":"app.http","message":"tailed"}`}}})
	return nil
}

type harness struct {
	t      *testing.T
	srv    *Server
	h      http.Handler
	logs   *fakeLogs
	tail   *fakeTail
	cfgDir string
	auth   *fakeAuth
	store  *personal.Store
}

func copyExampleConfig(t *testing.T) string {
	t.Helper()
	dst := t.TempDir()
	src := "../../examples/team-config"
	err := filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func newHarness(t *testing.T, stsErr error) *harness {
	t.Helper()
	return newHarnessWith(t, stsErr, nil)
}

func newHarnessWith(t *testing.T, stsErr error, conn Connection) *harness {
	t.Helper()
	return newHarnessDeps(t, func(d *Deps) {
		d.STS = fakeSTS{err: stsErr}
		d.Connection = conn
	})
}

// newHarnessDeps builds a harness on a copy of the example config; change
// adjusts the dependencies before the server is made.
func newHarnessDeps(t *testing.T, change func(*Deps)) *harness {
	t.Helper()
	store, err := personal.Open(context.Background(), filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	logs := &fakeLogs{}
	tail := &fakeTail{}
	dir := copyExampleConfig(t)
	auth := &fakeAuth{}
	deps := Deps{
		Source: configsource.Prepared{Source: configsource.Folder(dir), Dir: dir},
		Logs:   logs, STS: fakeSTS{}, Region: "eu-west-1",
		Store: store, Tail: tail, Token: testToken, Auth: auth,
		UI:  fstest.MapFS{"index.html": {Data: []byte("<html><head></head><body>app</body></html>")}, "app.js": {Data: []byte("js")}},
		Now: func() time.Time { return time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC) },
	}
	if change != nil {
		change(&deps)
	}
	srv, err := New(deps)
	if err != nil {
		t.Fatal(err)
	}
	return &harness{t: t, srv: srv, h: srv.Handler(), logs: logs, tail: tail, cfgDir: deps.Source.Dir, auth: auth, store: store}
}

func (h *harness) do(method, path string, body any) (*httptest.ResponseRecorder, envelopeIn) {
	h.t.Helper()
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, "http://localhost:7878"+path, rdr)
	req.Header.Set(TokenHeader, testToken)
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	var env envelopeIn
	_ = json.Unmarshal(rec.Body.Bytes(), &env)
	return rec, env
}

type envelopeIn struct {
	Data  json.RawMessage `json:"data"`
	Error *errorBody      `json:"error"`
}

const hour = int64(time.Hour / time.Millisecond)

func scopeBody(env string, spanMs int64, extra map[string]any) map[string]any {
	end := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC).UnixMilli()
	b := map[string]any{"environment": env, "apps": []string{"orders-api"}, "start": end - spanMs, "end": end}
	for k, v := range extra {
		b[k] = v
	}
	return b
}

func TestSecurityMiddleware(t *testing.T) {
	h := newHarness(t, nil)
	req := httptest.NewRequest("GET", "http://localhost:7878/api/bootstrap", nil)
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("no token: %d", rec.Code)
	}
	req = httptest.NewRequest("GET", "http://evil.example:7878/", nil)
	rec = httptest.NewRecorder()
	h.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("foreign host: %d", rec.Code)
	}
}

func TestUIInjectsToken(t *testing.T) {
	h := newHarness(t, nil)
	for _, path := range []string{"/", "/some/spa/route"} {
		rec := httptest.NewRecorder()
		h.h.ServeHTTP(rec, httptest.NewRequest("GET", "http://127.0.0.1:7878"+path, nil))
		if !strings.Contains(rec.Body.String(), `<meta name="plumb-token" content="secret-token">`) {
			t.Errorf("%s: token not injected: %s", path, rec.Body.String())
		}
	}
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, httptest.NewRequest("GET", "http://127.0.0.1:7878/app.js", nil))
	if rec.Body.String() != "js" {
		t.Errorf("static asset: %q", rec.Body.String())
	}
}

func TestBootstrap(t *testing.T) {
	h := newHarness(t, nil)
	rec, env := h.do("GET", "/api/bootstrap", nil)
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var b struct {
		Identity struct{ Account string }
		Catalog  struct {
			Environments []struct {
				Name   string
				Danger bool
				Apps   []struct{ Name string }
			}
		}
		Config struct {
			Queries  []struct{ ID string }
			Timeline struct {
				Request struct{ Source string }
				Jobs    struct{ ID string }
			}
		}
	}
	if err := json.Unmarshal(env.Data, &b); err != nil {
		t.Fatal(err)
	}
	if b.Identity.Account != "123456789012" || len(b.Catalog.Environments) != 2 || !b.Catalog.Environments[1].Danger {
		t.Errorf("bootstrap = %+v", b)
	}
	if len(b.Config.Queries) == 0 {
		t.Error("no queries")
	}
	if b.Config.Timeline.Request.Source != "access" || b.Config.Timeline.Jobs.ID == "" {
		t.Errorf("timeline = %+v", b.Config.Timeline)
	}
}

func TestBootstrapReportsCredentialError(t *testing.T) {
	h := newHarness(t, &smithy.GenericAPIError{Code: "ExpiredToken"})
	_, env := h.do("GET", "/api/bootstrap", nil)
	var b struct{ IdentityError *errorBody }
	json.Unmarshal(env.Data, &b)
	if b.IdentityError == nil || b.IdentityError.Code != CodeCredentials || !strings.Contains(b.IdentityError.Message, "sign in") {
		t.Errorf("identityError = %+v", b.IdentityError)
	}
}

func TestBootstrapKeepsLastGoodConfig(t *testing.T) {
	h := newHarness(t, nil)
	os.WriteFile(filepath.Join(h.cfgDir, "plumb.yaml"), []byte("logGroupPattern: broken\n"), 0o644)
	_, env := h.do("GET", "/api/bootstrap", nil)
	var b struct {
		ConfigError string
		Config      struct{ Queries []any }
	}
	json.Unmarshal(env.Data, &b)
	if b.ConfigError == "" || len(b.Config.Queries) == 0 {
		t.Errorf("want error and last good config, got %+v", b)
	}
}

func TestRunGuardrailAndStart(t *testing.T) {
	h := newHarness(t, nil)
	in := map[string]any{"text": "filter status >= 500", "sources": []string{"gateway"}}

	rec, env := h.do("POST", "/api/runs", scopeBody("production", 8*24*hour, map[string]any{"input": in}))
	if rec.Code != http.StatusConflict || env.Error.Code != CodeConfirm {
		t.Fatalf("want confirmation, got %d %s", rec.Code, rec.Body)
	}
	rec, _ = h.do("POST", "/api/runs", scopeBody("staging", 8*24*hour, map[string]any{"input": in}))
	if rec.Code != 200 {
		t.Errorf("staging should not need confirmation: %d %s", rec.Code, rec.Body)
	}
	rec, env = h.do("POST", "/api/runs", scopeBody("production", 8*24*hour, map[string]any{"input": in, "confirmed": true, "title": "5xx", "trail": "v1.x"}))
	if rec.Code != 200 {
		t.Fatalf("confirmed run: %d %s", rec.Code, rec.Body)
	}
	var run runResponse
	json.Unmarshal(env.Data, &run)
	if run.QueryID != "q-1" || !strings.HasPrefix(run.Query, `filter (ispresent(resourcePath) and ispresent(responseLatency))`) {
		t.Errorf("run = %+v", run)
	}

	rec, env = h.do("POST", "/api/runs", scopeBody("production", hour, map[string]any{"input": in, "mode": "histogram"}))
	json.Unmarshal(env.Data, &run)
	if rec.Code != 200 || run.Bin != "1m" || !strings.Contains(run.Query, "bin(1m)") {
		t.Errorf("histogram = %d %+v", rec.Code, run)
	}

	_, env = h.do("GET", "/api/history", nil)
	var hist []personal.HistoryEntry
	json.Unmarshal(env.Data, &hist)
	if len(hist) != 2 || hist[0].Title != "5xx" {
		t.Errorf("history = %+v", hist)
	}
}

func TestRunValidation(t *testing.T) {
	h := newHarness(t, nil)
	tests := []struct {
		name string
		body map[string]any
		code int
	}{
		{"unknown env", scopeBody("qa", hour, map[string]any{"input": map[string]any{}}), 400},
		{"unknown app", map[string]any{"environment": "staging", "apps": []string{"payments-api"}, "start": 0, "end": 1, "input": map[string]any{}}, 400},
		{"bad range", map[string]any{"environment": "staging", "start": 5, "end": 1, "input": map[string]any{}}, 400},
		{"bad mode", scopeBody("staging", hour, map[string]any{"input": map[string]any{}, "mode": "x"}), 400},
		{"bad param", scopeBody("staging", hour, map[string]any{"input": map[string]any{"text": "filter {{x}}"}}), 400},
		{"unknown json field", scopeBody("staging", hour, map[string]any{"bogus": 1}), 400},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, _ := h.do("POST", "/api/runs", tt.body)
			if rec.Code != tt.code {
				t.Errorf("got %d: %s", rec.Code, rec.Body)
			}
		})
	}
}

func TestPollAndStop(t *testing.T) {
	h := newHarness(t, nil)
	h.logs.rows = [][]types.ResultField{{{Field: aws.String("@message"), Value: aws.String(`{"resourcePath":"/v1/x","responseLatency":5}`)}}}
	rec, env := h.do("GET", "/api/runs/q-1", nil)
	if rec.Code != 200 || !strings.Contains(string(env.Data), `"@source":"gateway"`) {
		t.Errorf("poll = %d %s", rec.Code, env.Data)
	}
	if rec, _ := h.do("DELETE", "/api/runs/q-1", nil); rec.Code != 200 {
		t.Errorf("stop = %d", rec.Code)
	}
}

func TestRequestSet(t *testing.T) {
	h := newHarness(t, nil)
	for _, id := range []string{"r1", "r2", "r1", ""} {
		h.logs.rows = append(h.logs.rows, []types.ResultField{{Field: aws.String("plumb_request_id"), Value: aws.String(id)}})
	}
	body := scopeBody("production", hour, map[string]any{"input": map[string]any{
		"text": "filter status >= 500 | stats count(*) by route", "sources": []string{"gateway"},
		"filters": []map[string]any{{"field": "route", "raw": true, "op": "eq", "values": []string{"api.x"}}},
	}})
	rec, env := h.do("POST", "/api/request-sets", body)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var set RequestSet
	json.Unmarshal(env.Data, &set)
	if strings.Join(set.IDs, ",") != "r1,r2" || set.Total != 4 || set.Saturated {
		t.Errorf("set = %+v", set)
	}
	if !strings.Contains(h.logs.started[0], `filter (route = "api.x")`) {
		t.Errorf("query = %s", h.logs.started[0])
	}
}

func TestBuildRequestSetCap(t *testing.T) {
	rows := []map[string]string{{"plumb_request_id": "a"}, {"plumb_request_id": "b"}, {"plumb_request_id": "c"}}
	set := buildRequestSet(toRows(rows), 2, "q")
	if strings.Join(set.IDs, ",") != "a,b" || set.Total != 3 {
		t.Errorf("set = %+v", set)
	}
}

func TestSaveQuery(t *testing.T) {
	h := newHarness(t, nil)
	q := map[string]any{"name": "My errors", "sources": []string{"gateway"}, "query": "filter status >= 500\n| stats count(*) by route"}
	rec, _ := h.do("POST", "/api/saved-queries", map[string]any{"id": "my-errors", "query": q})
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	data, err := os.ReadFile(filepath.Join(h.cfgDir, "queries", "my-errors.yaml"))
	if err != nil || !strings.Contains(string(data), "name: My errors") {
		t.Errorf("file = %s, %v", data, err)
	}
	if rec, _ := h.do("POST", "/api/saved-queries", map[string]any{"id": "my-errors", "query": q}); rec.Code != http.StatusConflict {
		t.Errorf("duplicate = %d", rec.Code)
	}
	if rec, _ := h.do("POST", "/api/saved-queries", map[string]any{"id": "my-errors", "query": q, "overwrite": true}); rec.Code != 200 {
		t.Errorf("overwrite = %d", rec.Code)
	}
	if rec, _ := h.do("POST", "/api/saved-queries", map[string]any{"id": "Bad ID", "query": q}); rec.Code != 400 {
		t.Errorf("bad id = %d", rec.Code)
	}
	bad := map[string]any{"name": "x", "query": "filter {{nope}}"}
	if rec, _ := h.do("POST", "/api/saved-queries", map[string]any{"id": "bad", "query": bad}); rec.Code != 400 {
		t.Errorf("invalid query = %d", rec.Code)
	}
	_, env := h.do("GET", "/api/bootstrap", nil)
	if !strings.Contains(string(env.Data), `"my-errors"`) {
		t.Error("saved query not reloaded")
	}
}

func TestCompileEndpoint(t *testing.T) {
	h := newHarness(t, nil)
	rec, env := h.do("POST", "/api/compile", map[string]any{"input": map[string]any{"text": "stats count(*) by route", "sources": []string{"gateway"}}, "mode": "entries"})
	if rec.Code != 200 || !strings.Contains(string(env.Data), "sort @timestamp desc") {
		t.Errorf("%d %s", rec.Code, env.Data)
	}
}

func TestRunJobsMode(t *testing.T) {
	h := newHarness(t, nil)
	rec, env := h.do("POST", "/api/runs", scopeBody("staging", hour, map[string]any{"input": map[string]any{}, "mode": "jobs", "limit": 1000}))
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var run runResponse
	json.Unmarshal(env.Data, &run)
	if !strings.Contains(run.Query, "as plumb_job_id") || !strings.HasSuffix(run.Query, "sort @timestamp desc") {
		t.Errorf("query = %s", run.Query)
	}
	if got := h.logs.limits[len(h.logs.limits)-1]; got != insights.MaxLimit {
		t.Errorf("limit = %d, want the Insights maximum", got)
	}
}

func TestTail(t *testing.T) {
	h := newHarness(t, nil)
	spec := `{"environment":"production","apps":["orders-api"],"sources":["application"],"filters":[{"field":"account","op":"eq","values":["35"]}],"text":"filter status >= 500"}`
	srv := httptest.NewServer(h.h)
	defer srv.Close()
	url := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1) + "/api/tail?token=" + testToken + "&spec=" + urlEscape(spec)
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	s := string(body)
	for _, want := range []string{"event: meta", "conditions written in the query text", "event: batch", `"source":"application"`} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in %s", want, s)
		}
	}
	if !strings.Contains(h.tail.gotPattern, "$.account_id = 35") || !strings.HasPrefix(h.tail.gotARNs[0], "arn:aws:logs") {
		t.Errorf("pattern=%s arns=%v", h.tail.gotPattern, h.tail.gotARNs)
	}

	rec, env := h.do("POST", "/api/tail/preview", map[string]any{"sources": []string{"application"}})
	if rec.Code != 200 || !strings.Contains(string(env.Data), "app.*") {
		t.Errorf("preview = %d %s", rec.Code, env.Data)
	}
}

func TestTrailsAndFavourites(t *testing.T) {
	h := newHarness(t, nil)
	rec, env := h.do("POST", "/api/trails", map[string]any{"name": "Checkout", "trail": "v1.abc"})
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var tr personal.SavedTrail
	json.Unmarshal(env.Data, &tr)
	if _, env := h.do("GET", "/api/trails", nil); !strings.Contains(string(env.Data), "Checkout") {
		t.Error("trail not listed")
	}
	if rec, _ := h.do("DELETE", "/api/trails/"+itoa(tr.ID), nil); rec.Code != 200 {
		t.Errorf("delete = %d", rec.Code)
	}
	if rec, _ := h.do("DELETE", "/api/trails/"+itoa(tr.ID), nil); rec.Code != 404 {
		t.Errorf("delete again = %d", rec.Code)
	}
	if rec, _ := h.do("DELETE", "/api/trails/x", nil); rec.Code != 400 {
		t.Errorf("bad id = %d", rec.Code)
	}
	if rec, _ := h.do("PUT", "/api/favourites/slowest-endpoints", nil); rec.Code != 200 {
		t.Errorf("fav = %d", rec.Code)
	}
	_, env = h.do("GET", "/api/bootstrap", nil)
	if !strings.Contains(string(env.Data), `"favourites":["slowest-endpoints"]`) {
		t.Errorf("favourites missing: %s", env.Data)
	}
	if rec, _ := h.do("POST", "/api/config/reload", nil); rec.Code != 200 {
		t.Errorf("reload = %d", rec.Code)
	}
	if rec, _ := h.do("GET", "/api/catalog?refresh=1", nil); rec.Code != 200 {
		t.Errorf("catalog = %d", rec.Code)
	}
}

func TestTokenQueryParamOnlyForTail(t *testing.T) {
	h := newHarness(t, nil)
	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, httptest.NewRequest("GET", "http://localhost:7878/api/history?token="+testToken, nil))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("query token accepted on non-tail route: %d", rec.Code)
	}
}

func TestTailValidationErrorIsSSE(t *testing.T) {
	h := newHarness(t, nil)
	rec := httptest.NewRecorder()
	spec := urlEscape(`{"environment":"qa"}`)
	h.h.ServeHTTP(rec, httptest.NewRequest("GET", "http://localhost:7878/api/tail?token="+testToken+"&spec="+spec, nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "event: failure") || !strings.Contains(rec.Body.String(), "qa") {
		t.Errorf("got %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	h.h.ServeHTTP(rec, httptest.NewRequest("GET", "http://localhost:7878/api/tail?token="+testToken+"&spec=nope", nil))
	if !strings.Contains(rec.Body.String(), "invalid Live Tail spec") {
		t.Errorf("bad spec: %s", rec.Body)
	}
}

func TestRangeTooLong(t *testing.T) {
	h := newHarness(t, nil)
	rec, _ := h.do("POST", "/api/runs", scopeBody("staging", 500*24*hour, map[string]any{"input": map[string]any{}}))
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "400 days") {
		t.Errorf("got %d %s", rec.Code, rec.Body)
	}
}

func TestEditQuery(t *testing.T) {
	h := newHarness(t, nil)
	q := map[string]any{"name": "Mine", "query": "fields @message"}
	if rec, _ := h.do("POST", "/api/saved-queries", map[string]any{"id": "mine", "query": q}); rec.Code != 200 {
		t.Fatalf("create = %d %s", rec.Code, rec.Body)
	}
	edit := map[string]any{"query": map[string]any{"name": "Mine too", "query": "fields @log"}}
	if rec, _ := h.do("PUT", "/api/saved-queries/mine", edit); rec.Code != 200 {
		t.Fatalf("edit = %d %s", rec.Code, rec.Body)
	}
	if _, env := h.do("GET", "/api/bootstrap", nil); !strings.Contains(string(env.Data), `"Mine too"`) {
		t.Error("edited query not reloaded")
	}
	if rec, _ := h.do("PUT", "/api/saved-queries/unknown", edit); rec.Code != http.StatusNotFound {
		t.Errorf("unknown id = %d", rec.Code)
	}
	bad := map[string]any{"query": map[string]any{"name": "", "query": "x"}}
	if rec, _ := h.do("PUT", "/api/saved-queries/mine", bad); rec.Code != http.StatusBadRequest {
		t.Errorf("invalid = %d", rec.Code)
	}
	file := filepath.Join(h.cfgDir, "queries", "mine.yaml")
	if err := os.WriteFile(file, []byte("name: Pulled\nquery: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if rec, _ := h.do("PUT", "/api/saved-queries/mine", edit); rec.Code != http.StatusConflict {
		t.Errorf("changed on disk = %d", rec.Code)
	}
}

func TestDeleteQuery(t *testing.T) {
	h := newHarness(t, nil)
	q := map[string]any{"name": "Mine", "query": "fields @message"}
	if rec, _ := h.do("POST", "/api/saved-queries", map[string]any{"id": "mine", "query": q}); rec.Code != 200 {
		t.Fatalf("create = %d %s", rec.Code, rec.Body)
	}
	if rec, _ := h.do("DELETE", "/api/saved-queries/mine", nil); rec.Code != 200 {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(filepath.Join(h.cfgDir, "queries", "mine.yaml")); !os.IsNotExist(err) {
		t.Errorf("file still there: %v", err)
	}
	if _, env := h.do("GET", "/api/bootstrap", nil); strings.Contains(string(env.Data), `"Mine"`) {
		t.Error("deleted query still loaded")
	}
	if rec, _ := h.do("DELETE", "/api/saved-queries/mine", nil); rec.Code != http.StatusNotFound {
		t.Errorf("delete again = %d", rec.Code)
	}
	// The example's follow-ups open it.
	if rec, _ := h.do("DELETE", "/api/saved-queries/request-set-logs", nil); rec.Code != http.StatusConflict {
		t.Errorf("in use = %d %s", rec.Code, rec.Body)
	}
}

func TestSaveQueryRejectsYmlTwin(t *testing.T) {
	h := newHarness(t, nil)
	os.WriteFile(filepath.Join(h.cfgDir, "queries", "twin.yml"), []byte("name: T\nquery: x\n"), 0o644)
	rec, _ := h.do("POST", "/api/saved-queries", map[string]any{"id": "twin", "query": map[string]any{"name": "T2", "query": "y"}})
	if rec.Code != http.StatusConflict {
		t.Errorf("got %d %s", rec.Code, rec.Body)
	}
}

func TestReloadInvalidatesCatalogOnPatternChange(t *testing.T) {
	h := newHarness(t, nil)
	h.do("GET", "/api/catalog", nil)
	h.srv.mu.RLock()
	cached := h.srv.cat != nil
	h.srv.mu.RUnlock()
	if !cached {
		t.Fatal("catalog not cached")
	}
	main := filepath.Join(h.cfgDir, "plumb.yaml")
	data, _ := os.ReadFile(main)
	os.WriteFile(main, []byte(strings.Replace(string(data), "/{env}/services/{app}", "/{env}/svc/{app}", 1)), 0o644)
	h.do("POST", "/api/config/reload", nil)
	h.srv.mu.RLock()
	defer h.srv.mu.RUnlock()
	if h.srv.cat != nil {
		t.Error("catalog should be invalidated after the pattern changed")
	}
}

// A Compare Baseline (DECISIONS D54) goes through the same guardrails as the
// step it compares, and is not a new History entry.
func TestBaselineRunKeepsGuardrailsAndSkipsHistory(t *testing.T) {
	h := newHarness(t, nil)
	in := map[string]any{"text": "stats count(*) by route", "sources": []string{"gateway"}}

	rec, env := h.do("POST", "/api/runs", scopeBody("production", 8*24*hour, map[string]any{"input": in, "baseline": true}))
	if rec.Code != http.StatusConflict || env.Error.Code != CodeConfirm {
		t.Fatalf("want confirmation for a long production Baseline, got %d %s", rec.Code, rec.Body)
	}
	rec, _ = h.do("POST", "/api/runs", scopeBody("production", 8*24*hour, map[string]any{"input": in, "baseline": true, "confirmed": true, "limit": 500}))
	if rec.Code != 200 {
		t.Fatalf("confirmed Baseline: %d %s", rec.Code, rec.Body)
	}
	if got := h.logs.limits[len(h.logs.limits)-1]; got != 500 {
		t.Errorf("limit = %d, want the step's own", got)
	}
	_, env = h.do("GET", "/api/history", nil)
	var hist []personal.HistoryEntry
	json.Unmarshal(env.Data, &hist)
	if len(hist) != 0 {
		t.Errorf("history = %+v, want none for a Baseline", hist)
	}
}
