package controller

import (
	"context"
	"net/http"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	oncallv1 "github.com/jackzhoumg/easy-oncall/operator/api/v1alpha1"
	"github.com/jackzhoumg/easy-oncall/operator/internal/platform"
)

// HeartbeatReconciler 创建 heartbeat Monitor，并把打卡令牌写入 Secret。
type HeartbeatReconciler struct {
	client.Client
	Scheme   *runtime.Scheme
	Platform *platform.Client
	APIURL   string
}

type heartbeatMonitorAPI struct {
	ID             string `json:"id"`
	HeartbeatToken string `json:"heartbeat_token"`
	HeartbeatURL   string `json:"heartbeat_url"`
}

func (r *HeartbeatReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	var hb oncallv1.Heartbeat
	if err := r.Get(ctx, req.NamespacedName, &hb); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	if !hb.DeletionTimestamp.IsZero() {
		if controllerutil.ContainsFinalizer(&hb, finalizerName) {
			if hb.Status.PlatformID != "" {
				_ = r.Platform.Do(http.MethodDelete, "/api/v1/monitors/"+hb.Status.PlatformID, nil, nil)
			}
			controllerutil.RemoveFinalizer(&hb, finalizerName)
			return ctrl.Result{}, r.Update(ctx, &hb)
		}
		return ctrl.Result{}, nil
	}
	if !controllerutil.ContainsFinalizer(&hb, finalizerName) {
		controllerutil.AddFinalizer(&hb, finalizerName)
		if err := r.Update(ctx, &hb); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{Requeue: true}, nil
	}

	serviceID, err := lookupServiceID(r.Platform, hb.Spec.Service)
	if err != nil {
		hb.Status.Message = err.Error()
		_ = r.Status().Update(ctx, &hb)
		return ctrl.Result{RequeueAfter: 30 * time.Second}, nil
	}
	severity := hb.Spec.Severity
	if severity == "" {
		severity = "P2"
	}
	body := map[string]any{
		"name":             hb.Namespace + "-" + hb.Name,
		"type":             "heartbeat",
		"spec":             map[string]any{},
		"service_id":       serviceID,
		"severity":         severity,
		"interval_seconds": parseSeconds(hb.Spec.Interval, 60),
		"timeout_seconds":  5,
	}

	secretName := hb.Name + "-heartbeat"
	if hb.Status.PlatformID == "" {
		var created heartbeatMonitorAPI
		if err := r.Platform.Do(http.MethodPost, "/api/v1/monitors", body, &created); err != nil {
			hb.Status.Message = err.Error()
			_ = r.Status().Update(ctx, &hb)
			return ctrl.Result{}, err
		}
		if err := r.writeHeartbeatSecret(ctx, hb, secretName, created.HeartbeatToken); err != nil {
			return ctrl.Result{}, err
		}
		hb.Status.PlatformID = created.ID
		hb.Status.SecretName = secretName
		hb.Status.HeartbeatURL = r.APIURL + created.HeartbeatURL
	} else {
		_ = r.Platform.Do(http.MethodPut, "/api/v1/monitors/"+hb.Status.PlatformID, body, nil)
	}
	hb.Status.Message = "synced"
	return ctrl.Result{RequeueAfter: 60 * time.Second}, r.Status().Update(ctx, &hb)
}

func (r *HeartbeatReconciler) writeHeartbeatSecret(ctx context.Context, hb oncallv1.Heartbeat, name, token string) error {
	secret := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: hb.Namespace}}
	_, err := controllerutil.CreateOrUpdate(ctx, r.Client, secret, func() error {
		if err := controllerutil.SetControllerReference(&hb, secret, r.Scheme); err != nil {
			return err
		}
		secret.Type = corev1.SecretTypeOpaque
		secret.Data = map[string][]byte{"token": []byte(token), "url": []byte(r.APIURL + "/api/v1/heartbeats/" + token)}
		return nil
	})
	return err
}

func (r *HeartbeatReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).For(&oncallv1.Heartbeat{}).Owns(&corev1.Secret{}).Complete(r)
}
