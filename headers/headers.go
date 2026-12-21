// Package headers sets a few browser security headers consistently.
// CSP and HSTS are opt-in: the right policy depends on deployment and assets.
package headers

import "net/http"

type Options struct {
	// ContentSecurityPolicy must be designed for your actual scripts/assets.
	ContentSecurityPolicy string
	// EnableHSTS requires HTTPS for your entire origin (including behind a
	// correctly configured TLS-terminating reverse proxy).
	EnableHSTS bool
}

// Browser returns standard net/http middleware. It intentionally does not
// attempt to replace http.CrossOriginProtection or application authorization.
func Browser(options Options) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
			h.Set("X-Frame-Options", "DENY")
			if options.ContentSecurityPolicy != "" {
				h.Set("Content-Security-Policy", options.ContentSecurityPolicy)
			}
			if options.EnableHSTS {
				h.Set("Strict-Transport-Security", "max-age=31536000")
			}
			next.ServeHTTP(w, r)
		})
	}
}
