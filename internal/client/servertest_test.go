package client_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mvanhorn/agent-tincan/internal/client"
)

// distServer is a test relay backed by h, named for the download tests
// that first needed it; any client test may use it.
func distServer(t *testing.T, h http.HandlerFunc) *client.Relay {
	t.Helper()
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	r, err := client.NewRelay(ts.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	return r
}
