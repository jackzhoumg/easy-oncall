package controller

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/jackzhoumg/easy-oncall/internal/discover"
	oncallv1 "github.com/jackzhoumg/easy-oncall/operator/api/v1alpha1"
)

func testScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := oncallv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	return scheme
}

func TestServiceAnnotationCreatesAndDeletesMonitor(t *testing.T) {
	scheme := testScheme(t)
	svc := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name: "checkout", Namespace: "prod",
			Annotations: map[string]string{discover.EnabledKey: "true"},
		},
		Spec: corev1.ServiceSpec{Ports: []corev1.ServicePort{{Port: 8080}}},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(svc).WithStatusSubresource(&oncallv1.Monitor{}).Build()
	r := &ServiceDiscoveryReconciler{Client: c, Scheme: scheme}
	if _, err := r.Reconcile(context.Background(), reconcile.Request{NamespacedName: types.NamespacedName{Namespace: "prod", Name: "checkout"}}); err != nil {
		t.Fatal(err)
	}
	var mon oncallv1.Monitor
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "prod", Name: "auto-svc-prod-checkout"}, &mon); err != nil {
		t.Fatal(err)
	}
	if mon.Spec.HTTP == nil || mon.Spec.HTTP.URL != "http://checkout.prod.svc:8080/healthz" {
		t.Fatalf("spec %+v", mon.Spec.HTTP)
	}

	svc.Annotations[discover.EnabledKey] = "false"
	if err := c.Update(context.Background(), svc); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Reconcile(context.Background(), reconcile.Request{NamespacedName: types.NamespacedName{Namespace: "prod", Name: "checkout"}}); err != nil {
		t.Fatal(err)
	}
	err := c.Get(context.Background(), types.NamespacedName{Namespace: "prod", Name: "auto-svc-prod-checkout"}, &mon)
	if err == nil {
		t.Fatal("auto monitor should be deleted after annotation disabled")
	}
}

func TestHandwrittenMonitorBlocksDiscovery(t *testing.T) {
	scheme := testScheme(t)
	svc := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name: "checkout", Namespace: "prod",
			Annotations: map[string]string{discover.EnabledKey: "true"},
		},
		Spec: corev1.ServiceSpec{Ports: []corev1.ServicePort{{Port: 8080}}},
	}
	hand := &oncallv1.Monitor{
		ObjectMeta: metav1.ObjectMeta{Name: "checkout-api", Namespace: "prod"},
		Spec: oncallv1.MonitorSpec{
			Type: "http",
			HTTP: &oncallv1.MonitorHTTPSpec{URL: "http://checkout.prod.svc:8080/healthz"},
		},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(svc, hand).Build()
	r := &ServiceDiscoveryReconciler{Client: c, Scheme: scheme}
	if _, err := r.Reconcile(context.Background(), reconcile.Request{NamespacedName: types.NamespacedName{Namespace: "prod", Name: "checkout"}}); err != nil {
		t.Fatal(err)
	}
	var mon oncallv1.Monitor
	err := c.Get(context.Background(), types.NamespacedName{Namespace: "prod", Name: "auto-svc-prod-checkout"}, &mon)
	if err == nil {
		t.Fatal("handwritten CR should win")
	}
}

func TestIngressAnnotationCreatesHostMonitors(t *testing.T) {
	scheme := testScheme(t)
	ing := &networkingv1.Ingress{
		ObjectMeta: metav1.ObjectMeta{
			Name: "checkout", Namespace: "prod",
			Annotations: map[string]string{discover.EnabledKey: "true"},
		},
		Spec: networkingv1.IngressSpec{
			TLS:   []networkingv1.IngressTLS{{Hosts: []string{"www.example.com"}}},
			Rules: []networkingv1.IngressRule{{Host: "www.example.com"}, {Host: ""}},
		},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(ing).Build()
	r := &IngressDiscoveryReconciler{Client: c, Scheme: scheme}
	if _, err := r.Reconcile(context.Background(), reconcile.Request{NamespacedName: types.NamespacedName{Namespace: "prod", Name: "checkout"}}); err != nil {
		t.Fatal(err)
	}
	var mon oncallv1.Monitor
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "prod", Name: "auto-ing-prod-checkout-www-example-com"}, &mon); err != nil {
		t.Fatal(err)
	}
	if mon.Spec.HTTP.URL != "https://www.example.com:443/" {
		t.Fatalf("url %s", mon.Spec.HTTP.URL)
	}
}
