package controller

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	"github.com/jackzhoumg/easy-oncall/internal/discover"
	oncallv1 "github.com/jackzhoumg/easy-oncall/operator/api/v1alpha1"
)

// ServiceDiscoveryReconciler 根据 Service 注解生成带 ownerReference 的 Monitor CR。
type ServiceDiscoveryReconciler struct {
	client.Client
	Scheme *runtime.Scheme
}

func (r *ServiceDiscoveryReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	var svc corev1.Service
	if err := r.Get(ctx, req.NamespacedName, &svc); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	var firstPort int32
	if len(svc.Spec.Ports) > 0 {
		firstPort = svc.Spec.Ports[0].Port
	}
	drafts := discover.ServiceMonitors(discover.ServiceInput{
		Namespace: svc.Namespace, Name: svc.Name, Annotations: svc.Annotations, FirstPort: firstPort,
	})
	return ctrl.Result{}, syncDiscoveredMonitors(ctx, r.Client, r.Scheme, &svc, drafts)
}

func (r *ServiceDiscoveryReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).For(&corev1.Service{}).Owns(&oncallv1.Monitor{}).Complete(r)
}

// IngressDiscoveryReconciler 按 Ingress host 生成外网 Monitor CR。
type IngressDiscoveryReconciler struct {
	client.Client
	Scheme *runtime.Scheme
}

func (r *IngressDiscoveryReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	var ing networkingv1.Ingress
	if err := r.Get(ctx, req.NamespacedName, &ing); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	tlsHosts := map[string]struct{}{}
	for _, tls := range ing.Spec.TLS {
		for _, h := range tls.Hosts {
			tlsHosts[h] = struct{}{}
		}
	}
	hosts := make([]discover.IngressHost, 0)
	for _, rule := range ing.Spec.Rules {
		if rule.Host == "" {
			continue
		}
		_, tls := tlsHosts[rule.Host]
		hosts = append(hosts, discover.IngressHost{Host: rule.Host, TLS: tls})
	}
	drafts := discover.IngressMonitors(discover.IngressInput{
		Namespace: ing.Namespace, Name: ing.Name, Annotations: ing.Annotations, Hosts: hosts,
	})
	return ctrl.Result{}, syncDiscoveredMonitors(ctx, r.Client, r.Scheme, &ing, drafts)
}

func (r *IngressDiscoveryReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).For(&networkingv1.Ingress{}).Owns(&oncallv1.Monitor{}).Complete(r)
}

func syncDiscoveredMonitors(ctx context.Context, c client.Client, scheme *runtime.Scheme, owner client.Object, drafts []discover.MonitorDraft) error {
	var existing oncallv1.MonitorList
	if err := c.List(ctx, &existing, client.InNamespace(owner.GetNamespace())); err != nil {
		return err
	}
	handwritten := make([]string, 0)
	owned := map[string]oncallv1.Monitor{}
	for _, mon := range existing.Items {
		if mon.Labels[discover.DiscoveredLabel] == "true" && metav1.IsControlledBy(&mon, owner) {
			owned[mon.Name] = mon
			continue
		}
		if url := httpURL(mon); url != "" {
			handwritten = append(handwritten, url)
		}
	}

	wanted := map[string]discover.MonitorDraft{}
	for _, draft := range drafts {
		if discover.ConflictsWithHandwritten(draft.URL, handwritten) {
			continue
		}
		wanted[draft.Name] = draft
	}

	for name, mon := range owned {
		if _, ok := wanted[name]; !ok {
			if err := c.Delete(ctx, &mon); err != nil && !apierrors.IsNotFound(err) {
				return err
			}
		}
	}

	for _, draft := range wanted {
		mon := &oncallv1.Monitor{ObjectMeta: metav1.ObjectMeta{Name: draft.Name, Namespace: owner.GetNamespace()}}
		_, err := controllerutil.CreateOrUpdate(ctx, c, mon, func() error {
			if mon.Labels == nil {
				mon.Labels = map[string]string{}
			}
			mon.Labels[discover.DiscoveredLabel] = "true"
			if err := controllerutil.SetControllerReference(owner, mon, scheme); err != nil {
				return err
			}
			mon.Spec = draftToSpec(draft)
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func draftToSpec(draft discover.MonitorDraft) oncallv1.MonitorSpec {
	return oncallv1.MonitorSpec{
		Type:     "http",
		Interval: durationSeconds(draft.IntervalSeconds),
		Timeout:  durationSeconds(draft.TimeoutSeconds),
		Probes:   draft.Probes,
		HTTP: &oncallv1.MonitorHTTPSpec{
			URL:            draft.URL,
			Method:         "GET",
			ExpectedStatus: draft.ExpectStatus,
			Keyword:        draft.Keyword,
		},
		Alert: oncallv1.MonitorAlertSpec{Service: draft.Service, Severity: draft.Severity},
	}
}

func durationSeconds(sec int32) string {
	return fmt.Sprintf("%ds", sec)
}
