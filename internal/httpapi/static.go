package httpapi

import (
	"io/fs"
	"net/http"
)

// contentSecurityPolicy lets the UI load only its own files and call only
// this server: no inline scripts, no third-party scripts, styles or fonts.
const contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self'; " +
	"img-src 'self' data:; connect-src 'self'; font-src 'self'; " +
	"base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

// static serves the browser UI with security headers.
func static(ui fs.FS) http.Handler {
	files := http.FileServerFS(ui)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		h := w.Header()
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		// Embedded files have no modification time, so ask browsers to
		// revalidate; a new binary then shows the new UI straight away.
		h.Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	})
}
