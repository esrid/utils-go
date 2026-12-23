package headers

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBrowser(t *testing.T) {
	handler := Browser(Options{ContentSecurityPolicy: "default-src 'self'"})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("missing nosniff")
	}
	if w.Header().Get("Content-Security-Policy") != "default-src 'self'" {
		t.Fatal("CSP missing")
	}
	if w.Header().Get("Strict-Transport-Security") != "" {
		t.Fatal("HSTS should be opt-in")
	}
}

func TestBrowserPolicies(t *testing.T) {
	for name, tc := range map[string]struct {
		options Options
		want    map[string]string
	}{
		"defaults": {Options{}, map[string]string{
			"Permissions-Policy":           "camera=(), microphone=(), geolocation=()",
			"Cross-Origin-Opener-Policy":   "same-origin",
			"Cross-Origin-Resource-Policy": "same-origin",
		}},
		"overrides": {Options{
			PermissionsPolicy:         "camera=(self)",
			CrossOriginOpenerPolicy:   "same-origin-allow-popups",
			CrossOriginResourcePolicy: "cross-origin",
		}, map[string]string{
			"Permissions-Policy":           "camera=(self)",
			"Cross-Origin-Opener-Policy":   "same-origin-allow-popups",
			"Cross-Origin-Resource-Policy": "cross-origin",
		}},
	} {
		t.Run(name, func(t *testing.T) {
			w := httptest.NewRecorder()
			Browser(tc.options)(http.NotFoundHandler()).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
			for header, want := range tc.want {
				if got := w.Header().Get(header); got != want {
					t.Errorf("%s = %q, want %q", header, got, want)
				}
			}
		})
	}
}
