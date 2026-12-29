#!/usr/bin/env bash
# 把 Easy Oncall 控制面和 Operator 装到当前集群的 easy-oncall 命名空间。
# 默认拒绝名字里带 prod 的上下文，避免误装到生产集群。
set -euo pipefail

root="$(cd "$(dirname "$0")/../.." && pwd)"
ctx="$(kubectl config current-context)"

if [[ -n "${EASYONCALL_KUBE_CONTEXT:-}" && "$ctx" != "$EASYONCALL_KUBE_CONTEXT" ]]; then
  echo "当前上下文是 $ctx，与 EASYONCALL_KUBE_CONTEXT=$EASYONCALL_KUBE_CONTEXT 不一致。" >&2
  exit 1
fi

if [[ "$ctx" == *prod* && "${EASYONCALL_ALLOW_PROD:-}" != "1" ]]; then
  echo "当前上下文是 $ctx，名称包含 prod。确认要安装时设置 EASYONCALL_ALLOW_PROD=1。" >&2
  exit 1
fi

kubectl create namespace easy-oncall --dry-run=client -o yaml | kubectl apply -f -

# 已有共享 PostgreSQL 时，传入完整连接串即可复用实例，但仍应使用独立库和独立用户。
# 未传入时，脚本会在 easy-oncall 里起一个演示用的集群内 Postgres。
use_external_db=0
if [[ -n "${EASYONCALL_DATABASE_URL:-}" ]]; then
  use_external_db=1
fi

if ! kubectl -n easy-oncall get secret easy-oncall >/dev/null 2>&1; then
  master_key="$(openssl rand -hex 16)"
  api_token="$(openssl rand -hex 24)"
  admin_pass="$(openssl rand -hex 12)"
  secret_args=(
    --from-literal=master-key="$master_key"
    --from-literal=api-token="$api_token"
    --from-literal=bootstrap-admin-password="$admin_pass"
  )
  if [[ "$use_external_db" -eq 1 ]]; then
    secret_args+=(--from-literal=database-url="$EASYONCALL_DATABASE_URL")
  else
    pg_pass="$(openssl rand -hex 16)"
    secret_args+=(
      --from-literal=postgres-password="$pg_pass"
      --from-literal=database-url="postgres://easyoncall:${pg_pass}@postgres:5432/easyoncall?sslmode=disable"
    )
  fi
  kubectl -n easy-oncall create secret generic easy-oncall "${secret_args[@]}"
  echo "已生成 easy-oncall Secret。管理员密码只在本次输出一次："
  echo "admin / $admin_pass"
  echo "API token: $api_token"
fi

if [[ "$use_external_db" -eq 0 ]]; then
  kubectl apply -f "$root/deploy/k8s/postgres.yaml"
  kubectl -n easy-oncall rollout status deploy/postgres --timeout=180s
fi

kubectl apply -f "$root/deploy/k8s/control-plane.yaml"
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
