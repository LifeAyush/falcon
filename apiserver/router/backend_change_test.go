package router

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gorilla/mux"

	"github.com/LifeAyush/falcon/pkg/balancer"
	"github.com/LifeAyush/falcon/pkg/dynamic"
)

func TestBackendChange(t *testing.T) {
	loadCore(t, "")
	old, _ := url.Parse("http://old:1")
	srv := &balancer.Server{URL: old}
	dynamic.DyServers["a"] = srv
	defer delete(dynamic.DyServers, "a")
	m := mux.NewRouter()
	InitRouter(m)

	send := func(method, contentType, body string) int {
		req := httptest.NewRequest(method, "/apiStatus/backendChange", strings.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		rec := httptest.NewRecorder()
		m.ServeHTTP(rec, req)
		return rec.Code
	}

	const js = "application/json"
	valid := `{"varName":"a","url":"http://new:2"}`
	for _, c := range []struct {
		name, method, contentType, body string
		want                            int
	}{
		{"GET", http.MethodGet, js, valid, http.StatusMethodNotAllowed},
		{"form post from a browser", http.MethodPost, "text/plain", valid, http.StatusUnsupportedMediaType},
		{"not JSON", http.MethodPost, js, "nope", http.StatusBadRequest},
		{"body too large", http.MethodPost, js, `{"url":"` + strings.Repeat("a", 70<<10) + `"}`, http.StatusBadRequest},
		{"bad URL", http.MethodPost, js, `{"varName":"a","url":"garbage"}`, http.StatusBadRequest},
		{"unknown name", http.MethodPost, js, `{"varName":"zzz","url":"http://new:2"}`, http.StatusNotFound},
	} {
		if got := send(c.method, c.contentType, c.body); got != c.want {
			t.Errorf("%s: status %d, want %d", c.name, got, c.want)
		}
		if srv.GetURL() != old {
			t.Fatalf("%s: a rejected request changed the backend", c.name)
		}
	}

	srv.SetDead(true)
	if got := send(http.MethodPost, js+"; charset=utf-8", valid); got != http.StatusOK {
		t.Fatalf("valid change: status %d", got)
	}
	if srv.GetURL().Host != "new:2" {
		t.Errorf("backend is %s, want new:2", srv.GetURL())
	}
	if srv.GetIsDead() {
		t.Error("the new address should not inherit the old one's dead status")
	}
	srv.SetProbeResult(old, false)
	if srv.GetIsDead() {
		t.Error("a late probe of the old address must not mark the new one dead")
	}
}
