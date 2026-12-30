#!/usr/bin/env bash
# 把 Easy Oncall Terraform Provider 装进本机 filesystem mirror。
# 官方 Registry 可用后，公开用法仍是 tofu init，不必再跑这个脚本。
set -euo pipefail

VERSION="${EASYONCALL_PROVIDER_VERSION:-0.5.0}"
MIRROR="${EASYONCALL_PROVIDER_MIRROR:-${HOME}/.terraform.d/plugins}"
TFRC="${EASYONCALL_PROVIDER_TFRC:-${HOME}/.terraform.d/easy-oncall/cli.tfrc}"
REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"
case "$ARCH" in
  x86_64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
esac

BIN_NAME="terraform-provider-easyoncall_v${VERSION}"
SRC_DIR="${MIRROR}/registry.opentofu.org/jackzhoumg/easyoncall/${VERSION}/${OS}_${ARCH}"
TF_DIR="${MIRROR}/registry.terraform.io/jackzhoumg/easyoncall/${VERSION}/${OS}_${ARCH}"
mkdir -p "$SRC_DIR" "$TF_DIR" "$(dirname "$TFRC")"

(
  cd "${REPO_ROOT}/provider"
  CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o "${SRC_DIR}/${BIN_NAME}" .
)
cp "${SRC_DIR}/${BIN_NAME}" "${TF_DIR}/${BIN_NAME}"
chmod 755 "${SRC_DIR}/${BIN_NAME}" "${TF_DIR}/${BIN_NAME}"

cat > "$TFRC" <<EOF
provider_installation {
  filesystem_mirror {
    path    = "${MIRROR}"
    include = ["jackzhoumg/easyoncall"]
  }
  direct {
    exclude = ["jackzhoumg/easyoncall"]
  }
}
EOF

echo "installed jackzhoumg/easyoncall ${VERSION} to ${SRC_DIR}"
echo "cli config ${TFRC}"
