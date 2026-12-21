package httpapi

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// withOpener rebuilds the harness handler with a recording OpenURL.
func withOpener(h *harness, err error) *[]string {
	var opened []string
	h.srv.deps.OpenURL = func(u string) error {
		opened = append(opened, u)
		return err
	}
	h.h = h.srv.Handler()
	return &opened
}

func TestOpenExternalOpensHTTPSURLs(t *testing.T) {
	h := newHarness(t, nil)
	opened := withOpener(h, nil)

	rec, _ := h.do("POST", "/api/open-external", map[string]string{"url": "https://device.sso.eu-west-1.amazonaws.com/?user_code=ABCD"})

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	if len(*opened) != 1 || (*opened)[0] != "https://device.sso.eu-west-1.amazonaws.com/?user_code=ABCD" {
		t.Errorf("opened = %v", *opened)
	}
}

func TestOpenExternalRejectsOtherURLs(t *testing.T) {
	h := newHarness(t, nil)
	opened := withOpener(h, nil)

	for _, u := range []string{"http://example.com", "file:///etc/passwd", "javascript:alert(1)", "https://", "not a url", ""} {
		rec, env := h.do("POST", "/api/open-external", map[string]string{"url": u})
		if rec.Code != http.StatusBadRequest || env.Error == nil || env.Error.Code != CodeBadRequest {
			t.Errorf("%q: status %d, error %+v", u, rec.Code, env.Error)
		}
	}
	if len(*opened) != 0 {
		t.Errorf("opened = %v, want none", *opened)
	}
}

func TestOpenExternalReportsOpenerFailure(t *testing.T) {
	h := newHarness(t, nil)
	withOpener(h, errors.New("no browser"))

	rec, env := h.do("POST", "/api/open-external", map[string]string{"url": "https://example.com"})

	if rec.Code != http.StatusInternalServerError || env.Error == nil {
		t.Fatalf("status = %d, error %+v", rec.Code, env.Error)
	}
}

func TestOpenExternalIsNotAvailableInTheBrowser(t *testing.T) {
	h := newHarness(t, nil)

	rec, _ := h.do("POST", "/api/open-external", map[string]string{"url": "https://example.com"})

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
}

func TestIndexDeclaresTheDesktopShell(t *testing.T) {
	for _, tc := range []struct {
		name    string
		desktop bool
	}{{"browser", false}, {"desktop", true}} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, nil)
			if tc.desktop {
				withOpener(h, nil)
			}
			rec := httptest.NewRecorder()
			h.h.ServeHTTP(rec, httptest.NewRequest("GET", "http://localhost/", nil))
			body, _ := io.ReadAll(rec.Body)

			got := strings.Contains(string(body), `<meta name="plumb-shell" content="desktop">`)
			if got != tc.desktop {
				t.Errorf("desktop meta present = %v, want %v", got, tc.desktop)
			}
		})
	}
}

func TestIndexIncludesExtraHead(t *testing.T) {
	h := newHarness(t, nil)
	h.srv.deps.ExtraHead = `<script type="module" src="/wails/runtime.js"></script>`
	h.h = h.srv.Handler()

	rec := httptest.NewRecorder()
	h.h.ServeHTTP(rec, httptest.NewRequest("GET", "http://localhost/", nil))

	if !strings.Contains(rec.Body.String(), `<script type="module" src="/wails/runtime.js"></script></head>`) {
		t.Errorf("index.html head lacks the extra markup: %s", rec.Body)
	}
}

type savedFile struct {
	name    string
	content string
}

// withSaver rebuilds the harness handler with a recording SaveFile.
func withSaver(h *harness, saved bool, err error) *[]savedFile {
	var files []savedFile
	h.srv.deps.SaveFile = func(name string, content []byte) (bool, error) {
		files = append(files, savedFile{name, string(content)})
		return saved, err
	}
	h.h = h.srv.Handler()
	return &files
}

func TestSaveFileHandsTheExportToTheDesktopApp(t *testing.T) {
	h := newHarness(t, nil)
	files := withSaver(h, true, nil)

	rec, env := h.do("POST", "/api/save-file", map[string]string{"name": "plumb-2026.csv", "content": "a,b\n1,2\n"})

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	if len(*files) != 1 || (*files)[0] != (savedFile{"plumb-2026.csv", "a,b\n1,2\n"}) {
		t.Errorf("saved = %+v", *files)
	}
	if string(env.Data) != `{"saved":true}` {
		t.Errorf("data = %s", env.Data)
	}
}

func TestSaveFileReportsACancelledDialog(t *testing.T) {
	h := newHarness(t, nil)
	withSaver(h, false, nil)

	rec, env := h.do("POST", "/api/save-file", map[string]string{"name": "x.json", "content": "[]"})

	if rec.Code != http.StatusOK || string(env.Data) != `{"saved":false}` {
		t.Errorf("status = %d, data %s", rec.Code, env.Data)
	}
}

func TestSaveFileAcceptsExportsLargerThanOtherBodies(t *testing.T) {
	h := newHarness(t, nil)
	files := withSaver(h, true, nil)
	big := strings.Repeat("x", 2*maxBodyBytes)

	rec, _ := h.do("POST", "/api/save-file", map[string]string{"name": "big.csv", "content": big})

	if rec.Code != http.StatusOK || len(*files) != 1 || len((*files)[0].content) != len(big) {
		t.Errorf("status = %d, saved %d files", rec.Code, len(*files))
	}
}

func TestSaveFileRejectsNamesWithPaths(t *testing.T) {
	h := newHarness(t, nil)
	files := withSaver(h, true, nil)

	for _, name := range []string{"", "../x.csv", "dir/x.csv", `dir\x.csv`, ".", ".."} {
		rec, env := h.do("POST", "/api/save-file", map[string]string{"name": name, "content": "x"})
		if rec.Code != http.StatusBadRequest || env.Error == nil || env.Error.Code != CodeBadRequest {
			t.Errorf("%q: status %d, error %+v", name, rec.Code, env.Error)
		}
	}
	if len(*files) != 0 {
		t.Errorf("saved = %+v, want none", *files)
	}
}

func TestSaveFileReportsWriteFailure(t *testing.T) {
	h := newHarness(t, nil)
	withSaver(h, false, errors.New("disk full"))

	rec, env := h.do("POST", "/api/save-file", map[string]string{"name": "x.csv", "content": "x"})

	if rec.Code != http.StatusInternalServerError || env.Error == nil {
		t.Fatalf("status = %d, error %+v", rec.Code, env.Error)
	}
}

func TestSaveFileIsNotAvailableInTheBrowser(t *testing.T) {
	h := newHarness(t, nil)

	rec, _ := h.do("POST", "/api/save-file", map[string]string{"name": "x.csv", "content": "x"})

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
}
