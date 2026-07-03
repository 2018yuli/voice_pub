const els = {
  shell: document.querySelector(".companion-shell"),
  statusChip: document.getElementById("status-chip"),
  statusText: document.getElementById("status-text"),
  latestTranscript: document.getElementById("latest-transcript"),
  speechBubble: document.getElementById("speech-bubble"),
};

let lastTranscript = "";
let pollTimer = 0;

boot();

async function boot() {
  bindControls();
  await refreshState();
  pollTimer = window.setInterval(() => {
    void refreshState();
  }, 900);
}

function bindControls() {
  document.addEventListener("dblclick", () => {
    els.shell.classList.toggle("expanded");
  });
}

async function refreshState() {
  try {
    const response = await fetch("/api/voice/ui/state", { cache: "no-store" });
    if (!response.ok) {
      throw new Error(`request failed: ${response.status}`);
    }
    const payload = await response.json();
    renderState(payload);
  } catch {
    renderDisconnected();
  }
}

function renderState(state) {
  const latestTranscript = String(state.latestTranscript || "").trim();
  const captureActive = Boolean(state.captureActive);

  els.statusChip.classList.toggle("is-live", captureActive);
  els.statusText.textContent = captureActive ? "监听中" : "待命";

  if (latestTranscript) {
    els.latestTranscript.textContent = latestTranscript;
  } else {
    els.latestTranscript.textContent = captureActive
      ? "正在监听桌面音频..."
      : "等待桌面音频识别结果...";
  }

  if (latestTranscript && latestTranscript !== lastTranscript) {
    lastTranscript = latestTranscript;
    els.speechBubble.classList.remove("is-speaking");
    void els.speechBubble.offsetWidth;
    els.speechBubble.classList.add("is-speaking");
  }
}

function renderDisconnected() {
  els.statusChip.classList.remove("is-live");
  els.statusText.textContent = "未连接";
  els.latestTranscript.textContent = "等待语音服务启动...";
}

window.addEventListener("beforeunload", () => {
  if (pollTimer) {
    window.clearInterval(pollTimer);
  }
});
