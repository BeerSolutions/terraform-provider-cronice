package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// A redirect names a host the endpoint did not, so the API Key must not follow it.
func TestCall_doesNotFollowRedirects(t *testing.T) {
	var reached atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached.Store(true)
		_, _ = w.Write([]byte(`{"code":0}`))
	}))
	defer other.Close()
	secondary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusFound)
	}))
	defer secondary.Close()

	c, err := New(secondary.URL, "secret-key", nil, "test")
	if err != nil {
		t.Fatal(err)
	}
	err = c.Call(context.Background(), "get_event", Object{"id": "e1"}, nil)
	if err == nil || !strings.Contains(err.Error(), "redirects to") {
		t.Errorf("Call returned %v, want an error about the redirect", err)
	}
	if reached.Load() {
		t.Error("the request followed the redirect to another host")
	}
}
