#!/usr/bin/env bash
# 把 Easy Oncall 控制面和 Operator 装到当前集群的 easy-oncall 命名空间。
# 默认只允许 mgmt-eks，避免误装到生产上下文。
set -euo pipefail

root="$(cd "$(dirname "$0")/../.." && pwd)"
ctx="$(kubectl config current-context)"
allowed="${EASYONCALL_KUBE_CONTEXT:-mgmt-eks}"

if [[ "$ctx" != "$allowed" ]]; then
  echo "当前上下文是 $ctx，只允许 $allowed。若确认要装到别的集群，设置 EASYONCALL_KUBE_CONTEXT。" >&2
  exit 1
fi

kubectl create namespace easy-oncall --dry-run=client -o yaml | kubectl apply -f -

if ! kubectl -n easy-oncall get secret easy-oncall >/dev/null 2>&1; then
  pg_pass="$(openssl rand -hex 16)"
  master_key="$(openssl rand -hex 16)"
  api_token="$(openssl rand -hex 24)"
  admin_pass="$(openssl rand -hex 12)"
  kubectl -n easy-oncall create secret generic easy-oncall \
    --from-literal=postgres-password="$pg_pass" \
    --from-literal=database-url="postgres://easyoncall:${pg_pass}@postgres:5432/easyoncall?sslmode=disable" \
    --from-literal=master-key="$master_key" \
    --from-literal=api-token="$api_token" \
    --from-literal=bootstrap-admin-password="$admin_pass"
  echo "已生成 easy-oncall Secret。管理员密码只在本次输出一次："
  echo "admin / $admin_pass"
  echo "API token: $api_token"
fi

kubectl apply -f "$root/deploy/k8s/control-plane.yaml"
kubectl -n easy-oncall rollout status deploy/postgres --timeout=180s
kubectl -n easy-oncall rollout status deploy/api --timeout=180s
kubectl -n easy-oncall rollout status deploy/worker --timeout=180s
kubectl -n easy-oncall rollout status deploy/web --timeout=180s

kubectl apply -f "$root/operator/config/crd/oncall.easy.dev_probes.yaml"
kubectl apply -f "$root/operator/config/crd/oncall.easy.dev_monitors.yaml"
kubectl apply -f "$root/operator/config/crd/oncall.easy.dev_silences.yaml"
kubectl apply -f "$root/operator/config/crd/oncall.easy.dev_heartbeats.yaml"
kubectl apply -f "$root/operator/config/rbac.yaml"
kubectl -n easy-oncall create secret generic easy-oncall-api \
  --from-literal=token="$(kubectl -n easy-oncall get secret easy-oncall -o jsonpath='{.data.api-token}' | base64 -d)" \
  --dry-run=client -o yaml | kubectl apply -f -
kubectl apply -f "$root/operator/config/manager.yaml"
kubectl -n easy-oncall rollout status deploy/easy-oncall-operator --timeout=180s

echo "控制面和 Operator 已就绪。验收对象：kubectl apply -f examples/k8s/cluster-demo.yaml"
