#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
OUTPUT_ROOT="${1:-${PROJECT_ROOT}/dist}"
PACKAGE_NAME="${PACKAGE_NAME:-voice-linux-python}"
STAGE_DIR="${OUTPUT_ROOT}/${PACKAGE_NAME}"
ARCHIVE_PATH="${OUTPUT_ROOT}/${PACKAGE_NAME}.tar.gz"

mkdir -p "${OUTPUT_ROOT}"
rm -rf "${STAGE_DIR}"
mkdir -p "${STAGE_DIR}"

cp -a "${PROJECT_ROOT}/voice_app" "${STAGE_DIR}/voice_app"
cp -a "${PROJECT_ROOT}/web" "${STAGE_DIR}/web"
cp -a "${PROJECT_ROOT}/models" "${STAGE_DIR}/models"
cp -a "${PROJECT_ROOT}/data" "${STAGE_DIR}/data"
mkdir -p "${STAGE_DIR}/scripts"
cp "${PROJECT_ROOT}/scripts/install-python-deps.sh" "${STAGE_DIR}/scripts/install-python-deps.sh"
cp "${PROJECT_ROOT}/requirements.txt" "${STAGE_DIR}/requirements.txt"
cp "${PROJECT_ROOT}/README.md" "${STAGE_DIR}/README.md"

cat > "${STAGE_DIR}/start.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "${SCRIPT_DIR}"
if [[ ! -d "${SCRIPT_DIR}/.venv" ]]; then
  python3.8 -m venv "${SCRIPT_DIR}/.venv"
fi
PYTHON="${SCRIPT_DIR}/.venv/bin/python"
bash "${SCRIPT_DIR}/scripts/install-python-deps.sh" "${PYTHON}" "${SCRIPT_DIR}/requirements.txt"

export VOICE_MODELS_DIR="${VOICE_MODELS_DIR:-${SCRIPT_DIR}/models}"
export VOICE_DATA_DIR="${VOICE_DATA_DIR:-${SCRIPT_DIR}/data}"
export LD_LIBRARY_PATH="${VOICE_MODELS_DIR}/runtime/linux/x86_64-unknown-linux-gnu${LD_LIBRARY_PATH:+:${LD_LIBRARY_PATH}}"

exec "${PYTHON}" -m voice_app "$@"
EOF

chmod +x "${STAGE_DIR}/start.sh" "${STAGE_DIR}/scripts/install-python-deps.sh"
tar -C "${OUTPUT_ROOT}" -czf "${ARCHIVE_PATH}" "${PACKAGE_NAME}"

echo "Linux package ready: ${STAGE_DIR}"
echo "Linux archive ready: ${ARCHIVE_PATH}"
