package controller

import (
	"context"
	"net/http"
	"os"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	oncallv1 "github.com/jackzhoumg/easy-oncall/operator/api/v1alpha1"
	"github.com/jackzhoumg/easy-oncall/operator/internal/platform"
)

// ProbeReconciler 在平台登记 Probe，并维持一个只出站的 Deployment。
type ProbeReconciler struct {
	client.Client
	Scheme         *runtime.Scheme
	Platform       *platform.Client
	APIURL         string
	ProbeImage     string
	ProbeNamespace string
}

type probeAPI struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Status          string `json:"status"`
	LastHeartbeatAt string `json:"last_heartbeat_at"`
	RegisterToken   string `json:"register_token"`
}

func (r *ProbeReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	var probe oncallv1.Probe
	if err := r.Get(ctx, req.NamespacedName, &probe); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	ns := r.probeNamespace()

	if !probe.DeletionTimestamp.IsZero() {
		if controllerutil.ContainsFinalizer(&probe, finalizerName) {
			_ = r.Delete(ctx, &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: probeDeployName(probe.Name), Namespace: ns}})
			_ = r.Delete(ctx, &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: probeSecretName(probe.Name), Namespace: ns}})
			_ = r.Delete(ctx, &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Name: probePVCName(probe.Name), Namespace: ns}})
			if probe.Status.PlatformID != "" {
				_ = r.Platform.Do(http.MethodDelete, "/api/v1/probes/"+probe.Status.PlatformID, nil, nil)
			}
			controllerutil.RemoveFinalizer(&probe, finalizerName)
			if err := r.Update(ctx, &probe); err != nil {
				return ctrl.Result{}, err
			}
		}
		return ctrl.Result{}, nil
	}

	if !controllerutil.ContainsFinalizer(&probe, finalizerName) {
		controllerutil.AddFinalizer(&probe, finalizerName)
		if err := r.Update(ctx, &probe); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{Requeue: true}, nil
	}

	id, token, err := r.ensurePlatformProbe(probe)
	if err != nil {
		probe.Status.Message = err.Error()
		_ = r.Status().Update(ctx, &probe)
		return ctrl.Result{}, err
	}
	if token != "" {
		if err := r.ensureSecret(ctx, ns, probe.Name, token); err != nil {
			return ctrl.Result{}, err
		}
	}
	if err := r.ensurePVC(ctx, ns, probe.Name); err != nil {
		return ctrl.Result{}, err
	}
	if err := r.ensureDeployment(ctx, ns, probe); err != nil {
		return ctrl.Result{}, err
	}

	var latest probeAPI
	_ = r.Platform.Do(http.MethodGet, "/api/v1/probes/"+id, nil, &latest)
	probe.Status.PlatformID = id
	probe.Status.Phase = latest.Status
	probe.Status.LastHeartbeatAt = latest.LastHeartbeatAt
	probe.Status.Message = "synced"
	if err := r.Status().Update(ctx, &probe); err != nil && !apierrors.IsConflict(err) {
		return ctrl.Result{}, err
	}
	return ctrl.Result{RequeueAfter: 30 * time.Second}, nil
}

func (r *ProbeReconciler) ensurePlatformProbe(probe oncallv1.Probe) (string, string, error) {
	if probe.Status.PlatformID != "" {
		var current probeAPI
		err := r.Platform.Do(http.MethodGet, "/api/v1/probes/"+probe.Status.PlatformID, nil, &current)
		if err == nil {
			if current.Status == "pending" {
				var rotated probeAPI
				if rotErr := r.Platform.Do(http.MethodPost, "/api/v1/probes/"+current.ID+"/register-token", map[string]any{}, &rotated); rotErr == nil {
					return current.ID, rotated.RegisterToken, nil
				}
			}
			return current.ID, "", nil
		}
		if !platform.IsNotFound(err) {
			return "", "", err
		}
	}
	items, err := platform.ListAll[probeAPI](r.Platform, "/api/v1/probes")
	if err != nil {
		return "", "", err
	}
	for _, item := range items {
		if item.Name == probe.Name {
			return item.ID, "", nil
		}
	}
	allow := probe.Spec.AllowPrivateTargets
	body := map[string]any{
		"name":                  probe.Name,
		"location":              probe.Spec.Location,
		"allow_private_targets": allow,
	}
	var created probeAPI
	if err := r.Platform.Do(http.MethodPost, "/api/v1/probes", body, &created); err != nil {
		return "", "", err
	}
	return created.ID, created.RegisterToken, nil
}

func (r *ProbeReconciler) ensureSecret(ctx context.Context, ns, name, token string) error {
	secret := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: probeSecretName(name), Namespace: ns}}
	_, err := controllerutil.CreateOrUpdate(ctx, r.Client, secret, func() error {
		secret.Type = corev1.SecretTypeOpaque
		if secret.Data == nil {
			secret.Data = map[string][]byte{}
		}
		secret.Data["register-token"] = []byte(token)
		return nil
	})
	return err
}

func (r *ProbeReconciler) ensureDeployment(ctx context.Context, ns string, probe oncallv1.Probe) error {
	labels := map[string]string{"app": probeDeployName(probe.Name), "oncall.easy.dev/probe": probe.Name}
	replicas := int32(1)
	runAsNonRoot := true
	runAsUser := int64(65532)
	allowPriv := false
	readOnly := true
	dep := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: probeDeployName(probe.Name), Namespace: ns}}
	_, err := controllerutil.CreateOrUpdate(ctx, r.Client, dep, func() error {
		dep.Labels = labels
		dep.Spec.Replicas = &replicas
		dep.Spec.Selector = &metav1.LabelSelector{MatchLabels: labels}
		dep.Spec.Template.Labels = labels
		dep.Spec.Template.Spec.SecurityContext = &corev1.PodSecurityContext{
			RunAsNonRoot: &runAsNonRoot,
			RunAsUser:    &runAsUser,
			FSGroup:      &runAsUser,
		}
		dep.Spec.Template.Spec.Containers = []corev1.Container{{
			Name:            "probe",
			Image:           r.probeImage(),
			ImagePullPolicy: corev1.PullIfNotPresent,
			Env: []corev1.EnvVar{
				{Name: "EASYONCALL_API_URL", Value: r.APIURL},
				{Name: "EASYONCALL_PROBE_REGISTER_TOKEN", ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{
					LocalObjectReference: corev1.LocalObjectReference{Name: probeSecretName(probe.Name)},
					Key:                  "register-token",
				}}},
				{Name: "EASYONCALL_PROBE_CREDENTIAL_FILE", Value: "/var/lib/easy-oncall/credential"},
			},
			VolumeMounts: []corev1.VolumeMount{{Name: "data", MountPath: "/var/lib/easy-oncall"}},
			Resources: corev1.ResourceRequirements{
				Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("20m"), corev1.ResourceMemory: resource.MustParse("32Mi")},
				Limits:   corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("200m"), corev1.ResourceMemory: resource.MustParse("128Mi")},
			},
			SecurityContext: &corev1.SecurityContext{
				AllowPrivilegeEscalation: &allowPriv,
				ReadOnlyRootFilesystem:   &readOnly,
				RunAsNonRoot:             &runAsNonRoot,
				RunAsUser:                &runAsUser,
				Capabilities: &corev1.Capabilities{
					Drop: []corev1.Capability{"ALL"},
					Add:  []corev1.Capability{"NET_RAW"},
				},
			},
		}}
		// 注册令牌只能用一次。凭证必须落到 PVC，Pod 重启后才能继续拉任务。
		dep.Spec.Template.Spec.Volumes = []corev1.Volume{{
			Name: "data",
			VolumeSource: corev1.VolumeSource{PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{
				ClaimName: probePVCName(probe.Name),
			}},
		}}
		dep.Spec.Template.Spec.AutomountServiceAccountToken = boolPtr(false)
		return nil
	})
	return err
}

func (r *ProbeReconciler) ensurePVC(ctx context.Context, ns, name string) error {
	pvc := &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Name: probePVCName(name), Namespace: ns}}
	_, err := controllerutil.CreateOrUpdate(ctx, r.Client, pvc, func() error {
		if pvc.Spec.AccessModes == nil {
			pvc.Spec.AccessModes = []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce}
		}
		if pvc.Spec.Resources.Requests == nil {
			pvc.Spec.Resources.Requests = corev1.ResourceList{
				corev1.ResourceStorage: resource.MustParse("64Mi"),
			}
		}
		return nil
	})
	return err
}

func (r *ProbeReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).For(&oncallv1.Probe{}).Complete(r)
}

func (r *ProbeReconciler) probeNamespace() string {
	if r.ProbeNamespace != "" {
		return r.ProbeNamespace
	}
	if v := os.Getenv("EASYONCALL_PROBE_NAMESPACE"); v != "" {
		return v
	}
	return "easy-oncall"
}

func (r *ProbeReconciler) probeImage() string {
	if r.ProbeImage != "" {
		return r.ProbeImage
	}
	if v := os.Getenv("EASYONCALL_PROBE_IMAGE"); v != "" {
		return v
	}
	return "easy-oncall-probe:0.5.0"
}

func probeDeployName(name string) string { return "easy-oncall-probe-" + name }
func probeSecretName(name string) string { return "easy-oncall-probe-" + name }
func probePVCName(name string) string    { return "easy-oncall-probe-" + name }

func boolPtr(v bool) *bool { return &v }
