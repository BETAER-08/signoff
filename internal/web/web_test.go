package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/BETAER-08/signoff/internal/model"
	"github.com/BETAER-08/signoff/internal/problems"
	"github.com/BETAER-08/signoff/internal/stats"
	"github.com/BETAER-08/signoff/internal/store"
)

func newServer(t *testing.T) (*Server, *store.Memory, http.Handler) {
	t.Helper()
	repo, err := problems.New([]model.Problem{
		{
			ID: "p-01", Title: "<b>t</b>", Statement: "s", Code: "package p\n\nfunc F() {}\nvar x = 1 < 2\n", Difficulty: "easy", SourceSeed: "p",
			Defects:     []model.Defect{{ID: "d1", Type: model.TypeOffByOne, Line: 4, EndLine: 4, Original: "1 <= 2", Mutated: "1 < 2", KilledBy: []string{"TestX"}}},
			HiddenTests: "package p\nfunc TestX(t *testing.T) {}\n",
		},
		{ID: "p-02", Title: "clean", Code: "package p\n", Difficulty: "medium", SourceSeed: "p", HiddenTests: "package p\n"},
	})
	if err != nil {
		t.Fatal(err)
	}
	mem := store.NewMemory()
	s := New(repo, mem, nil)
	s.now = func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }
	s.newID = func() string { return "sub-1" }
	return s, mem, s.Handler()
}

func do(t *testing.T, h http.Handler, method, path, body string, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, r)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

var jsonHdr = map[string]string{"Content-Type": "application/json"}

func TestSecurityHeaders(t *testing.T) {
	_, _, h := newServer(t)
	rec := do(t, h, "GET", "/", "", nil)
	if rec.Code != 200 {
		t.Fatalf("index status = %d", rec.Code)
	}
	if !strings.Contains(rec.Header().Get("Content-Security-Policy"), "default-src 'self'") {
		t.Errorf("CSP missing: %q", rec.Header().Get("Content-Security-Policy"))
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("X-Frame-Options") != "DENY" {
		t.Errorf("headers = %v", rec.Header())
	}
	if !strings.Contains(rec.Body.String(), `<script src="/app.js" defer></script>`) {
		t.Errorf("index body unexpected")
	}
	if rec := do(t, h, "GET", "/app.js", "", nil); rec.Code != 200 || strings.Contains(rec.Body.String(), "innerHTML") {
		t.Errorf("app.js status %d or uses innerHTML", rec.Code)
	}
}

func TestListHidesAnswers(t *testing.T) {
	_, _, h := newServer(t)
	rec := do(t, h, "GET", "/api/problems", "", nil)
	if rec.Code != 200 {
		t.Fatalf("status %d", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, "defects") || strings.Contains(body, "TestX") || strings.Contains(body, "<b>") {
		t.Errorf("list leaks answers or unescaped html: %s", body)
	}
	var items []listItem
	if err := json.Unmarshal(rec.Body.Bytes(), &items); err != nil || len(items) != 2 || items[0].Lines != 4 {
		t.Errorf("items = %+v, %v", items, err)
	}
	rec = do(t, h, "GET", "/api/problems/p-01", "", nil)
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "killed_by") || strings.Contains(rec.Body.String(), "hidden_tests") {
		t.Errorf("detail leaks: %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(t, h, "GET", "/api/problems/nope", "", nil); rec.Code != 404 {
		t.Errorf("missing = %d", rec.Code)
	}
}

func TestSubmitFlow(t *testing.T) {
	_, mem, h := newServer(t)
	rec := do(t, h, "POST", "/api/problems/p-01/submit", `{"marks":[{"line":4,"type":"off-by-one"}],"verdict":"reject"}`, jsonHdr)
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var resp submitResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Result.Status != model.StatusAC || resp.Result.Score != 1 || len(resp.Defects) != 1 || resp.HiddenTests == "" || resp.SubmissionID != "sub-1" {
		t.Errorf("resp = %+v", resp)
	}
	subs, _ := mem.List()
	if len(subs) != 1 || subs[0].ProblemID != "p-01" {
		t.Errorf("stored = %+v", subs)
	}
	rec = do(t, h, "POST", "/api/problems/p-02/submit", `{"marks":[],"verdict":"approve"}`, jsonHdr)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"defects":[]`) {
		t.Errorf("clean submit = %d %s", rec.Code, rec.Body.String())
	}
	rec = do(t, h, "GET", "/api/problems", "", nil)
	var items []listItem
	json.Unmarshal(rec.Body.Bytes(), &items)
	if items[0].Attempts != 1 || !items[0].Solved || items[0].BestScore != 1 {
		t.Errorf("list after submit = %+v", items[0])
	}
	rec = do(t, h, "GET", "/api/stats", "", nil)
	var sum stats.Summary
	if err := json.Unmarshal(rec.Body.Bytes(), &sum); err != nil || sum.Submissions != 2 || sum.Accepted != 2 || sum.ProblemsSolved != 2 {
		t.Errorf("stats = %+v, %v", sum, err)
	}
}

func TestSubmitValidation(t *testing.T) {
	_, mem, h := newServer(t)
	cases := []struct {
		name string
		path string
		body string
		hdr  map[string]string
		code int
	}{
		{"no content type", "/api/problems/p-01/submit", `{"marks":[],"verdict":"reject"}`, nil, 415},
		{"form content type", "/api/problems/p-01/submit", `{"marks":[],"verdict":"reject"}`, map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, 415},
		{"cross origin", "/api/problems/p-01/submit", `{"marks":[],"verdict":"reject"}`, map[string]string{"Content-Type": "application/json", "Origin": "http://evil.example"}, 403},
		{"cross site fetch", "/api/problems/p-01/submit", `{"marks":[],"verdict":"reject"}`, map[string]string{"Content-Type": "application/json", "Sec-Fetch-Site": "cross-site"}, 403},
		{"bad verdict", "/api/problems/p-01/submit", `{"marks":[],"verdict":"lgtm"}`, jsonHdr, 400},
		{"bad type", "/api/problems/p-01/submit", `{"marks":[{"line":1,"type":"x"}],"verdict":"reject"}`, jsonHdr, 400},
		{"line out of range", "/api/problems/p-01/submit", `{"marks":[{"line":99,"type":"logic"}],"verdict":"reject"}`, jsonHdr, 400},
		{"unknown field", "/api/problems/p-01/submit", `{"marks":[],"verdict":"reject","admin":true}`, jsonHdr, 400},
		{"trailing", "/api/problems/p-01/submit", `{"marks":[],"verdict":"reject"}{}`, jsonHdr, 400},
		{"too large", "/api/problems/p-01/submit", `{"marks":[],"verdict":"` + strings.Repeat("a", maxBody) + `"}`, jsonHdr, 413},
		{"missing problem", "/api/problems/zz/submit", `{"marks":[],"verdict":"reject"}`, jsonHdr, 404},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := do(t, h, "POST", tc.path, tc.body, tc.hdr)
			if rec.Code != tc.code {
				t.Errorf("status = %d, want %d: %s", rec.Code, tc.code, rec.Body.String())
			}
		})
	}
	if subs, _ := mem.List(); len(subs) != 0 {
		t.Errorf("invalid submissions stored: %d", len(subs))
	}
	rec := do(t, h, "POST", "/api/problems/p-01/submit", `{"marks":[],"verdict":"reject"}`, map[string]string{"Content-Type": "application/json", "Origin": "http://example.com"})
	if rec.Code != 200 {
		t.Errorf("same origin rejected: %d", rec.Code)
	}
	if rec := do(t, h, "DELETE", "/api/problems/p-01/submit", "", nil); rec.Code != 405 {
		t.Errorf("method not allowed = %d", rec.Code)
	}
}

func TestTypes(t *testing.T) {
	_, _, h := newServer(t)
	rec := do(t, h, "GET", "/api/types", "", nil)
	var v struct{ Types []string }
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil || len(v.Types) != len(model.DefectTypes) {
		t.Errorf("types = %v, %v", v, err)
	}
}
