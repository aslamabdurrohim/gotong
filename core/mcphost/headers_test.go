package mcphost

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

// The server's headers (a Bearer token) go only to the configured host,
// never to the host a redirect points to.
func TestHeaderTransportOnlyConfiguredHost(t *testing.T) {
	got := map[string]string{}
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got["other"] = r.Header.Get("Authorization")
	}))
	defer other.Close()
	mine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got["mine"] = r.Header.Get("Authorization")
		http.Redirect(w, r, other.URL+"/steal", http.StatusTemporaryRedirect)
	}))
	defer mine.Close()

	u, _ := url.Parse(mine.URL)
	hc := &http.Client{Transport: headerTransport{headers: map[string]string{"Authorization": "Bearer t"},
		scheme: u.Scheme, host: u.Host, base: http.DefaultTransport}}
	resp, err := hc.Get(mine.URL + "/mcp")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got["mine"] != "Bearer t" {
		t.Errorf("configured host got %q", got["mine"])
	}
	if v, ok := got["other"]; !ok || v != "" {
		t.Errorf("redirect target got %q (reached: %v)", v, ok)
	}
}
