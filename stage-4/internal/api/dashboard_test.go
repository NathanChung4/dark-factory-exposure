package api_test

import (
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

func TestDashboardNeedsNoTokenAndNoOtherHost(t *testing.T) {
	s := start(t)
	elsewhere := regexp.MustCompile(`(?i)(https?:)?//[a-z0-9-]+\.[a-z]`)
	for path, kind := range map[string]string{
		"/dashboard": "text/html", "/dashboard/app.css": "text/css", "/dashboard/app.js": "text/javascript",
	} {
		response, err := http.Get(s.http.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(response.Body)
		response.Body.Close()
		if err != nil || response.StatusCode != 200 || !strings.HasPrefix(response.Header.Get("Content-Type"), kind) {
			t.Fatalf("%s: %d %s %v", path, response.StatusCode, response.Header.Get("Content-Type"), err)
		}
		if !strings.HasPrefix(response.Header.Get("Content-Security-Policy"), "default-src 'none'") {
			t.Errorf("%s has no content security policy", path)
		}
		if found := elsewhere.Find(data); found != nil {
			t.Errorf("%s names another host: %s", path, found)
		}
	}
	s.refused(405, "method_not_allowed", "POST", "/dashboard", "", "", "")
}
