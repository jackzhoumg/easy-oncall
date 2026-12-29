package client

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClientSendsBearerAndReadsJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			t.Fatalf("auth %s", r.Header.Get("Authorization"))
		}
		if r.URL.Path != "/api/v1/services" || r.Method != http.MethodPost {
			t.Fatalf("%s %s", r.Method, r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "svc-1", "name": "checkout"})
	}))
	defer srv.Close()

	c := New(srv.URL, "tok")
	var out struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := c.Do(http.MethodPost, "/api/v1/services", map[string]any{"name": "checkout"}, &out); err != nil {
		t.Fatal(err)
	}
	if out.ID != "svc-1" || out.Name != "checkout" {
		t.Fatalf("%+v", out)
	}
}

func TestClientNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"not_found"}`))
	}))
	defer srv.Close()
	err := New(srv.URL, "tok").Do(http.MethodGet, "/api/v1/services/missing", nil, &map[string]any{})
	if !IsNotFound(err) {
		t.Fatalf("got %v", err)
	}
}
