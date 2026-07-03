const FLOAT_STATE_KEY = "voice_float_state_v1";
const AVATAR_STORAGE_KEY = "voice_float_avatar";
const DEFAULT_AVATAR = "/web/avatar-anime.svg";
const channel = new BroadcastChannel("voice-float-channel");

const els = {
  avatar: document.getElementById("float-avatar-image"),
  statusText: document.getElementById("float-status-text"),
  latestTranscript: document.getElementById("latest-transcript"),
  historyCount: document.getElementById("float-history-count"),
  transcriptList: document.getElementById("float-transcript-list"),
};

boot();

function boot() {
  applyAvatar(localStorage.getItem(AVATAR_STORAGE_KEY) || DEFAULT_AVATAR);
  restoreState();

  channel.addEventListener("message", (event) => {
    const payload = event.data || {};
    if (payload.type === "state") {
      renderState(payload.state || {});
    }
    if (payload.type === "avatar" && payload.src) {
      applyAvatar(payload.src);
    }
  });

  window.addEventListener("storage", (event) => {
    if (event.key === AVATAR_STORAGE_KEY) {
      applyAvatar(event.newValue || DEFAULT_AVATAR);
    }
    if (event.key === FLOAT_STATE_KEY) {
      restoreState();
    }
  });
}

function restoreState() {
  try {
    const raw = localStorage.getItem(FLOAT_STATE_KEY);
    if (!raw) {
      renderState({});
      return;
    }
    renderState(JSON.parse(raw));
  } catch {
    renderState({});
  }
}

function renderState(state) {
  const latest = state.latestTranscript || "等待识别结果...";
  const transcripts = Array.isArray(state.transcripts) ? state.transcripts : [];
  const statusText = state.statusText || "等待开始";

  els.latestTranscript.textContent = latest;
  els.statusText.textContent = statusText;
  els.historyCount.textContent = `${transcripts.length} 条`;

  if (!transcripts.length) {
    els.transcriptList.innerHTML = '<div class="transcript-empty">识别结果会显示在这里。</div>';
    return;
  }

  els.transcriptList.innerHTML = transcripts.map((item) => `
    <article class="transcript-item">
      <div class="transcript-meta">片段 ${item.index} · ${escapeHTML(item.time)}</div>
      <div>${escapeHTML(item.text)}</div>
    </article>
  `).join("");
}

function applyAvatar(src) {
  els.avatar.src = src;
}

function escapeHTML(value) {
  return String(value)
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&#39;");
}
