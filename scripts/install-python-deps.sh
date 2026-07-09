#!/usr/bin/env bash
set -euo pipefail

PYTHON_PATH="${1:?python path is required}"
REQUIREMENTS_PATH="${2:?requirements path is required}"
MIRROR_URL="${PIP_INDEX_URL:-https://mirrors.aliyun.com/pypi/simple/}"
PROXY_URL="${PIP_PROXY:-}"

if [[ -z "${PROXY_URL}" ]] && command -v nc >/dev/null 2>&1 && nc -z 127.0.0.1 7890 >/dev/null 2>&1; then
  PROXY_URL="http://127.0.0.1:7890"
fi

pip_install() {
  "${PYTHON_PATH}" -m pip install --disable-pip-version-check --retries 3 --timeout 60 "$@"
}

if [[ -n "${PROXY_URL}" ]]; then
  echo "Installing Python dependencies through proxy: ${PROXY_URL}"
  if pip_install --proxy "${PROXY_URL}" 'pip<25.1' && pip_install --proxy "${PROXY_URL}" -r "${REQUIREMENTS_PATH}"; then
    exit 0
  fi
  echo "Proxy install failed, fallback to mirror: ${MIRROR_URL}" >&2
fi

echo "Installing Python dependencies from mirror: ${MIRROR_URL}"
export NO_PROXY="*"
export no_proxy="*"
pip_install -i "${MIRROR_URL}" \
  --trusted-host mirrors.aliyun.com \
  --trusted-host pypi.tuna.tsinghua.edu.cn \
  --trusted-host pypi.mirrors.ustc.edu.cn \
  'pip<25.1'
pip_install -i "${MIRROR_URL}" \
  --trusted-host mirrors.aliyun.com \
  --trusted-host pypi.tuna.tsinghua.edu.cn \
  --trusted-host pypi.mirrors.ustc.edu.cn \
  -r "${REQUIREMENTS_PATH}"
