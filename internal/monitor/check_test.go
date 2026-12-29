package monitor

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHTTPCheckSucceedsOnExpectedStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(srv.Close)

	got := runHTTP(map[string]any{"url": srv.URL, "expected_status": []any{float64(200)}}, 2*time.Second)
	if !got.OK {
		t.Fatalf("%+v", got)
	}
}

func TestHTTPCheckFailsOnKeyword(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("healthy"))
	}))
	t.Cleanup(srv.Close)

	got := runHTTP(map[string]any{"url": srv.URL, "keyword": "ready"}, 2*time.Second)
	if got.OK || got.Error == "" {
		t.Fatalf("%+v", got)
	}
}

func TestHTTPCheckDeniesPrivateTarget(t *testing.T) {
	got := RunCheck(CheckRequest{
		Type:         "http",
		Spec:         map[string]any{"url": "http://10.0.0.8/healthz"},
		Timeout:      time.Second,
		AllowPrivate: false,
	})
	if got.OK || got.Error != "private_target_denied" {
		t.Fatalf("%+v", got)
	}
}

func TestTCPCheckSucceeds(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(srv.Close)

	got := runTCP(map[string]any{"host": srv.Listener.Addr().String()}, 2*time.Second)
	if !got.OK {
		t.Fatalf("%+v", got)
	}
}
