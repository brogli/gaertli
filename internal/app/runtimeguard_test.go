// Requirements: QA-SEC-04

package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func serveGuarded(r *http.Request) (*httptest.ResponseRecorder, bool) {
	reached := false
	next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true })
	rec := httptest.NewRecorder()
	assetMiddleware(next).ServeHTTP(rec, r)
	return rec, reached
}

func runtimeCall(method string, body string, fromRuntime bool) *http.Request {
	r := httptest.NewRequest(method, "/wails/runtime?object=0&method=1&args=%7B%7D", strings.NewReader(body))
	if fromRuntime {
		r.Header.Set("x-wails-client-id", "page")
	}
	return r
}

func TestRuntimeGetNeverReachesABinding(t *testing.T) {
	rec, reached := serveGuarded(runtimeCall(http.MethodGet, "", true))
	if reached || rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != http.MethodPost {
		t.Fatalf("reached %v, status %d, Allow %q; want refused with 405 and Allow: POST", reached, rec.Code, rec.Header().Get("Allow"))
	}
}

func TestRuntimePostWithoutClientIDNeverReachesABinding(t *testing.T) {
	rec, reached := serveGuarded(runtimeCall(http.MethodPost, "", false))
	if reached || rec.Code != http.StatusForbidden {
		t.Fatalf("reached %v, status %d; want refused with 403", reached, rec.Code)
	}
}

func TestRuntimeCallFromTheRuntimePassesThrough(t *testing.T) {
	if _, reached := serveGuarded(runtimeCall(http.MethodPost, `{"object":0,"method":1}`, true)); !reached {
		t.Fatal("the runtime's POST did not reach the runtime handler")
	}
}

func TestAssetGetPassesThrough(t *testing.T) {
	if _, reached := serveGuarded(httptest.NewRequest(http.MethodGet, "/index.html", nil)); !reached {
		t.Fatal("an asset GET did not reach the asset handler")
	}
}
