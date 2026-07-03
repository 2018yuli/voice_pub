#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
OUTPUT_ROOT="${1:-${PROJECT_ROOT}/dist}"
PACKAGE_NAME="${PACKAGE_NAME:-voice-linux-amd64}"
STAGE_DIR="${OUTPUT_ROOT}/${PACKAGE_NAME}"
ARCHIVE_PATH="${OUTPUT_ROOT}/${PACKAGE_NAME}.tar.gz"

mkdir -p "${OUTPUT_ROOT}"
rm -rf "${STAGE_DIR}"
mkdir -p "${STAGE_DIR}"

export GOOS=linux
export GOARCH=amd64
export CGO_ENABLED=1

pushd "${PROJECT_ROOT}" >/dev/null
go build -buildvcs=false -tags sherpa -o "${STAGE_DIR}/voice" ./main.go ./memory.go
popd >/dev/null

cp -a "${PROJECT_ROOT}/models" "${STAGE_DIR}/models"
cp -a "${PROJECT_ROOT}/data" "${STAGE_DIR}/data"
cp "${PROJECT_ROOT}/README.md" "${STAGE_DIR}/README.md"

cat > "${STAGE_DIR}/start.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
export VOICE_MODELS_DIR="${VOICE_MODELS_DIR:-${SCRIPT_DIR}/models}"
export VOICE_DATA_DIR="${VOICE_DATA_DIR:-${SCRIPT_DIR}/data}"
export LD_LIBRARY_PATH="${VOICE_MODELS_DIR}/runtime/linux/x86_64-unknown-linux-gnu${LD_LIBRARY_PATH:+:${LD_LIBRARY_PATH}}"

exec "${SCRIPT_DIR}/voice" "$@"
EOF

chmod +x "${STAGE_DIR}/voice" "${STAGE_DIR}/start.sh"
tar -C "${OUTPUT_ROOT}" -czf "${ARCHIVE_PATH}" "${PACKAGE_NAME}"

echo "Linux package ready: ${STAGE_DIR}"
echo "Linux archive ready: ${ARCHIVE_PATH}"
