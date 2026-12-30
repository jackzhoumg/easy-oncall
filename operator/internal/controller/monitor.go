package controller

import (
	"context"
	"net/http"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	oncallv1 "github.com/jackzhoumg/easy-oncall/operator/api/v1alpha1"
	"github.com/jackzhoumg/easy-oncall/operator/internal/platform"
)

// MonitorReconciler 把 Monitor CR 同步到平台 API，并把状态写回 CR。
type MonitorReconciler struct {
	client.Client
	Scheme   *runtime.Scheme
	Platform *platform.Client
}

type monitorAPI struct {
	ID              string `json:"id"`
	LastStatus      string `json:"last_status"`
	ConsecutiveFail int32  `json:"consecutive_fail"`
	Enabled         bool   `json:"enabled"`
}

func (r *MonitorReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	var mon oncallv1.Monitor
	if err := r.Get(ctx, req.NamespacedName, &mon); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	if !mon.DeletionTimestamp.IsZero() {
		if controllerutil.ContainsFinalizer(&mon, finalizerName) {
			if mon.Status.PlatformID != "" {
				// 删除 CR 只停用平台 Monitor，保留历史拨测结果。
				_ = r.Platform.Do(http.MethodDelete, "/api/v1/monitors/"+mon.Status.PlatformID, nil, nil)
			}
			controllerutil.RemoveFinalizer(&mon, finalizerName)
			if err := r.Update(ctx, &mon); err != nil {
				return ctrl.Result{}, err
			}
		}
		return ctrl.Result{}, nil
	}

	if !controllerutil.ContainsFinalizer(&mon, finalizerName) {
		controllerutil.AddFinalizer(&mon, finalizerName)
		if err := r.Update(ctx, &mon); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{Requeue: true}, nil
	}

	serviceID, err := lookupServiceID(r.Platform, mon.Spec.Alert.Service)
	if err != nil {
		mon.Status.Message = err.Error()
		_ = r.Status().Update(ctx, &mon)
		return ctrl.Result{RequeueAfter: 30 * time.Second}, nil
	}
	probeIDs, err := lookupProbeIDs(r.Platform, mon.Spec.Probes)
	if err != nil && mon.Spec.Type != "heartbeat" {
		mon.Status.Message = err.Error()
		_ = r.Status().Update(ctx, &mon)
		return ctrl.Result{RequeueAfter: 30 * time.Second}, nil
	}
	body := monitorBody(&mon, serviceID, probeIDs)

	var out monitorAPI
	if mon.Status.PlatformID == "" {
		if err := r.Platform.Do(http.MethodPost, "/api/v1/monitors", body, &out); err != nil {
			mon.Status.Message = err.Error()
			_ = r.Status().Update(ctx, &mon)
			return ctrl.Result{}, err
		}
	} else {
		if err := r.Platform.Do(http.MethodPut, "/api/v1/monitors/"+mon.Status.PlatformID, body, &out); err != nil {
			if platform.IsNotFound(err) {
				mon.Status.PlatformID = ""
				_ = r.Status().Update(ctx, &mon)
				return ctrl.Result{Requeue: true}, nil
			}
			mon.Status.Message = err.Error()
			_ = r.Status().Update(ctx, &mon)
			return ctrl.Result{}, err
		}
		// 删除 CR 只会停用平台 Monitor。CR 还在但平台侧被停用时才恢复。
		// 已启用的 Monitor 不能每次同步都 resume，否则会清掉连续失败计数。
		if !out.Enabled {
			if err := r.Platform.Do(http.MethodPost, "/api/v1/monitors/"+mon.Status.PlatformID+"/resume", map[string]any{}, &out); err != nil {
				mon.Status.Message = err.Error()
				_ = r.Status().Update(ctx, &mon)
				return ctrl.Result{}, err
			}
		}
	}

	mon.Status.PlatformID = out.ID
	mon.Status.LastStatus = out.LastStatus
	mon.Status.ConsecutiveFail = out.ConsecutiveFail
	mon.Status.Message = "synced"
	if err := r.Status().Update(ctx, &mon); err != nil && !apierrors.IsConflict(err) {
		return ctrl.Result{}, err
	}
	return ctrl.Result{RequeueAfter: 30 * time.Second}, nil
}

func (r *MonitorReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).For(&oncallv1.Monitor{}).Complete(r)
}
