// Package dashboard is the page operations reads the fleet with. It is plain
// HTML, CSS and JavaScript, built into the binary, and it reads the fleet
// through the same API as any other caller.
package dashboard

import (
	"embed"
	"net/http"
)

//go:embed assets
var assets embed.FS

// policy lets the page load and call nothing but the service it came from.
const policy = "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; " +
	"img-src data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// File serves one of the page's files.
func File(name, contentType string) http.HandlerFunc {
	data, err := assets.ReadFile("assets/" + name)
	if err != nil {
		panic("dashboard: " + err.Error())
	}
	return func(w http.ResponseWriter, _ *http.Request) {
		header := w.Header()
		header.Set("Content-Type", contentType)
		header.Set("Content-Security-Policy", policy)
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Referrer-Policy", "no-referrer")
		header.Set("Cache-Control", "no-cache")
		_, _ = w.Write(data) // a browser that has gone away can ask again
	}
}
