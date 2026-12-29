package controller

import (
	"context"
	"net/http"
	"time"

	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	oncallv1 "github.com/jackzhoumg/easy-oncall/operator/api/v1alpha1"
	"github.com/jackzhoumg/easy-oncall/operator/internal/platform"
)

// SilenceReconciler 把集群静默同步到平台。
type SilenceReconciler struct {
	client.Client
	Scheme   *runtime.Scheme
	Platform *platform.Client
}

type silenceAPI struct {
	ID string `json:"id"`
}

func (r *SilenceReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	var sil oncallv1.Silence
	if err := r.Get(ctx, req.NamespacedName, &sil); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	if !sil.DeletionTimestamp.IsZero() {
		if controllerutil.ContainsFinalizer(&sil, finalizerName) {
			if sil.Status.PlatformID != "" {
				_ = r.Platform.Do(http.MethodDelete, "/api/v1/silences/"+sil.Status.PlatformID, nil, nil)
			}
			controllerutil.RemoveFinalizer(&sil, finalizerName)
			return ctrl.Result{}, r.Update(ctx, &sil)
		}
		return ctrl.Result{}, nil
	}
	if !controllerutil.ContainsFinalizer(&sil, finalizerName) {
		controllerutil.AddFinalizer(&sil, finalizerName)
		if err := r.Update(ctx, &sil); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{Requeue: true}, nil
	}

	body := map[string]any{
		"matchers":  sil.Spec.Matchers,
		"starts_at": sil.Spec.StartsAt,
		"ends_at":   sil.Spec.EndsAt,
		"comment":   sil.Spec.Comment,
	}
	if sil.Spec.Service != "" {
		id, err := lookupServiceID(r.Platform, sil.Spec.Service)
		if err != nil {
			sil.Status.Message = err.Error()
			_ = r.Status().Update(ctx, &sil)
			return ctrl.Result{RequeueAfter: 30 * time.Second}, nil
		}
		body["service_id"] = id
	}
	var out silenceAPI
	if sil.Status.PlatformID == "" {
		if err := r.Platform.Do(http.MethodPost, "/api/v1/silences", body, &out); err != nil {
			sil.Status.Message = err.Error()
			_ = r.Status().Update(ctx, &sil)
			return ctrl.Result{}, err
		}
	} else if err := r.Platform.Do(http.MethodPut, "/api/v1/silences/"+sil.Status.PlatformID, body, &out); err != nil {
		sil.Status.Message = err.Error()
		_ = r.Status().Update(ctx, &sil)
		return ctrl.Result{}, err
	}
	sil.Status.PlatformID = out.ID
	sil.Status.Message = "synced"
	return ctrl.Result{RequeueAfter: 60 * time.Second}, r.Status().Update(ctx, &sil)
}

func (r *SilenceReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).For(&oncallv1.Silence{}).Complete(r)
}
