package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	oncallv1 "github.com/jackzhoumg/easy-oncall/operator/api/v1alpha1"
	"github.com/jackzhoumg/easy-oncall/operator/internal/platform"
)

func TestMonitorCRCreatesPlatformMonitor(t *testing.T) {
	var created bool
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/services":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{{"id": "svc-1", "name": "checkout"}},
				"total": 1,
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/probes":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{{"id": "probe-1", "name": "in-cluster"}},
				"total": 1,
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/monitors":
			created = true
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "mon-1", "last_status": "pending", "consecutive_fail": 0, "enabled": true,
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer api.Close()

	scheme := testScheme(t)
	mon := &oncallv1.Monitor{
		ObjectMeta: metav1.ObjectMeta{Name: "checkout-api", Namespace: "prod"},
		Spec: oncallv1.MonitorSpec{
			Type:   "http",
			Probes: []string{"in-cluster"},
			HTTP:   &oncallv1.MonitorHTTPSpec{URL: "http://checkout.prod.svc:8080/healthz"},
			Alert:  oncallv1.MonitorAlertSpec{Service: "checkout", Severity: "P2"},
		},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(mon).WithStatusSubresource(&oncallv1.Monitor{}).Build()
	r := &MonitorReconciler{Client: c, Scheme: scheme, Platform: platform.New(api.URL, "tok")}

	// 第一次加上 finalizer，第二次才真正同步到平台。
	req := reconcile.Request{NamespacedName: types.NamespacedName{Namespace: "prod", Name: "checkout-api"}}
	if _, err := r.Reconcile(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Reconcile(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if !created {
		t.Fatal("platform monitor was not created")
	}
	var got oncallv1.Monitor
	if err := c.Get(context.Background(), req.NamespacedName, &got); err != nil {
		t.Fatal(err)
	}
	if got.Status.PlatformID != "mon-1" {
		t.Fatalf("status %+v", got.Status)
	}
}

func TestMonitorReconcileDoesNotResumeEnabledMonitor(t *testing.T) {
	resumeCalls := 0
	api := monitorSyncAPI(t, true, &resumeCalls)
	defer api.Close()

	scheme := testScheme(t)
	mon := syncedMonitor()
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(mon).WithStatusSubresource(&oncallv1.Monitor{}).Build()
	r := &MonitorReconciler{Client: c, Scheme: scheme, Platform: platform.New(api.URL, "tok")}

	req := reconcile.Request{NamespacedName: types.NamespacedName{Namespace: "prod", Name: "checkout-api"}}
	if _, err := r.Reconcile(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if resumeCalls != 0 {
		t.Fatalf("enabled monitor was resumed %d times", resumeCalls)
	}
}

func TestMonitorReconcileResumesDisabledMonitor(t *testing.T) {
	resumeCalls := 0
	api := monitorSyncAPI(t, false, &resumeCalls)
	defer api.Close()

	scheme := testScheme(t)
	mon := syncedMonitor()
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(mon).WithStatusSubresource(&oncallv1.Monitor{}).Build()
	r := &MonitorReconciler{Client: c, Scheme: scheme, Platform: platform.New(api.URL, "tok")}

	req := reconcile.Request{NamespacedName: types.NamespacedName{Namespace: "prod", Name: "checkout-api"}}
	if _, err := r.Reconcile(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if resumeCalls != 1 {
		t.Fatalf("disabled monitor resume calls = %d", resumeCalls)
	}
}

func syncedMonitor() *oncallv1.Monitor {
	return &oncallv1.Monitor{
		ObjectMeta: metav1.ObjectMeta{
			Name:       "checkout-api",
			Namespace:  "prod",
			Finalizers: []string{finalizerName},
		},
		Spec: oncallv1.MonitorSpec{
			Type:   "http",
			Probes: []string{"in-cluster"},
			HTTP:   &oncallv1.MonitorHTTPSpec{URL: "http://checkout.prod.svc:8080/healthz"},
			Alert:  oncallv1.MonitorAlertSpec{Service: "checkout", Severity: "P2"},
		},
		Status: oncallv1.MonitorStatus{PlatformID: "mon-1"},
	}
}

func monitorSyncAPI(t *testing.T, enabled bool, resumeCalls *int) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/services":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{{"id": "svc-1", "name": "checkout"}},
				"total": 1,
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/probes":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{{"id": "probe-1", "name": "in-cluster"}},
				"total": 1,
			})
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/monitors/mon-1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "mon-1", "last_status": "up", "consecutive_fail": 2, "enabled": enabled,
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/monitors/mon-1/resume":
			*resumeCalls++
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "mon-1", "last_status": "pending", "consecutive_fail": 0, "enabled": true,
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}
