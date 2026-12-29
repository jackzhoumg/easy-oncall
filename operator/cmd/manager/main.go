package main

import (
	"os"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	oncallv1 "github.com/jackzhoumg/easy-oncall/operator/api/v1alpha1"
	"github.com/jackzhoumg/easy-oncall/operator/internal/controller"
	"github.com/jackzhoumg/easy-oncall/operator/internal/platform"
)

func main() {
	ctrl.SetLogger(zap.New(zap.UseDevMode(true)))
	scheme := runtime.NewScheme()
	utilruntime.Must(clientgoscheme.AddToScheme(scheme))
	utilruntime.Must(oncallv1.AddToScheme(scheme))
	utilruntime.Must(corev1.AddToScheme(scheme))
	utilruntime.Must(networkingv1.AddToScheme(scheme))

	apiURL := getenv("EASYONCALL_API_URL", "http://127.0.0.1:8080")
	token := os.Getenv("EASYONCALL_API_TOKEN")
	if token == "" {
		ctrl.Log.Error(nil, "EASYONCALL_API_TOKEN is required")
		os.Exit(1)
	}

	mgr, err := ctrl.NewManager(ctrl.GetConfigOrDie(), ctrl.Options{
		Scheme:                 scheme,
		Metrics:                metricsserver.Options{BindAddress: "0"},
		HealthProbeBindAddress: ":8082",
	})
	if err != nil {
		ctrl.Log.Error(err, "unable to start manager")
		os.Exit(1)
	}

	api := platform.New(apiURL, token)
	if err := (&controller.MonitorReconciler{Client: mgr.GetClient(), Scheme: scheme, Platform: api}).SetupWithManager(mgr); err != nil {
		ctrl.Log.Error(err, "monitor controller")
		os.Exit(1)
	}
	if err := (&controller.ProbeReconciler{Client: mgr.GetClient(), Scheme: scheme, Platform: api, APIURL: apiURL}).SetupWithManager(mgr); err != nil {
		ctrl.Log.Error(err, "probe controller")
		os.Exit(1)
	}
	if err := (&controller.SilenceReconciler{Client: mgr.GetClient(), Scheme: scheme, Platform: api}).SetupWithManager(mgr); err != nil {
		ctrl.Log.Error(err, "silence controller")
		os.Exit(1)
	}
	if err := (&controller.HeartbeatReconciler{Client: mgr.GetClient(), Scheme: scheme, Platform: api, APIURL: apiURL}).SetupWithManager(mgr); err != nil {
		ctrl.Log.Error(err, "heartbeat controller")
		os.Exit(1)
	}
	if err := (&controller.ServiceDiscoveryReconciler{Client: mgr.GetClient(), Scheme: scheme}).SetupWithManager(mgr); err != nil {
		ctrl.Log.Error(err, "service discovery")
		os.Exit(1)
	}
	if err := (&controller.IngressDiscoveryReconciler{Client: mgr.GetClient(), Scheme: scheme}).SetupWithManager(mgr); err != nil {
		ctrl.Log.Error(err, "ingress discovery")
		os.Exit(1)
	}

	_ = mgr.AddHealthzCheck("healthz", healthz.Ping)
	_ = mgr.AddReadyzCheck("readyz", healthz.Ping)
	if err := mgr.Start(ctrl.SetupSignalHandler()); err != nil {
		ctrl.Log.Error(err, "manager stopped")
		os.Exit(1)
	}
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
