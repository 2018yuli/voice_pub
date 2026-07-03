const SAMPLE_RATE = 16000;
const SEGMENT_MS = 6000;
const MIN_SEGMENT_SECONDS = 0.8;
const PRE_ROLL_SECONDS = 0.35;
const DEFAULT_AVATAR = "/web/avatar-anime.svg";
const AVATAR_STORAGE_KEY = "voice_float_avatar";

const channel = new BroadcastChannel("voice-float-channel");
const AudioContextCtor = window.AudioContext || window.webkitAudioContext;

const els = {
  asrStatus: document.getElementById("asr-status"),
  asrStatusDetail: document.getElementById("asr-status-detail"),
  vadStatus: document.getElementById("vad-status"),
  vadStatusDetail: document.getElementById("vad-status-detail"),
  ttsStatus: document.getElementById("tts-status"),
  ttsStatusDetail: document.getElementById("tts-status-detail"),
  kwsStatus: document.getElementById("kws-status"),
  kwsStatusDetail: document.getElementById("kws-status-detail"),
  captureState: document.getElementById("capture-state"),
  captureSeconds: document.getElementById("capture-seconds"),
  segmentCount: document.getElementById("segment-count"),
  segmentLength: document.getElementById("segment-length"),
  transcriptList: document.getElementById("transcript-list"),
  latestTranscript: document.getElementById("latest-transcript"),
  eventLog: document.getElementById("event-log"),
  startCapture: document.getElementById("start-capture"),
  stopCapture: document.getElementById("stop-capture"),
  flushCapture: document.getElementById("flush-capture"),
  openFloatWindow: document.getElementById("open-float-window"),
  clearTranscript: document.getElementById("clear-transcript"),
  ttsText: document.getElementById("tts-text"),
  runTts: document.getElementById("run-tts"),
  ttsAudio: document.getElementById("tts-audio"),
  wakeFile: document.getElementById("wake-file"),
  runKwsFile: document.getElementById("run-kws-file"),
  runKwsLast: document.getElementById("run-kws-last"),
  kwsResult: document.getElementById("kws-result"),
  avatarUpload: document.getElementById("avatar-upload"),
  resetAvatar: document.getElementById("reset-avatar"),
  avatarPreview: document.getElementById("avatar-preview"),
};

const state = {
  companionWindow: null,
  companionMode: "none",
  popupBlockedNotified: false,
  statuses: {
    asr: null,
    vad: null,
    tts: null,
    kws: null,
  },
  capture: {
    active: false,
    mode: "fixed",
    stream: null,
    audioContext: null,
    processor: null,
    source: null,
    silentGain: null,
    flushTimer: null,
    sentSegments: 0,
    requestChain: Promise.resolve(),
    vadChain: Promise.resolve(),
    fixedChunks: [],
    fixedSampleCount: 0,
    vad: {
      recentChunks: [],
      recentSampleCount: 0,
      activeChunks: [],
      activeSampleCount: 0,
      inSpeech: false,
      activeSpeechId: 0,
    },
  },
  transcripts: [],
  lastPCMBase64: "",
};

const MIN_SEGMENT_SAMPLES = Math.round(SAMPLE_RATE * MIN_SEGMENT_SECONDS);
const PRE_ROLL_SAMPLES = Math.round(SAMPLE_RATE * PRE_ROLL_SECONDS);

void boot();

async function boot() {
  restoreAvatar();
  bindEvents();
  renderTranscript();
  updateCaptureUI();
  updateCaptureMetrics();

  try {
    await refreshStatuses();
  } catch (error) {
    logEvent(`状态检查失败：${error.message}`);
  }

  void pushUIState();
  publishFloatState();
}

function bindEvents() {
  els.startCapture.addEventListener("click", startDesktopCapture);
  els.stopCapture.addEventListener("click", () => {
    void stopDesktopCapture({ flush: true });
  });
  els.flushCapture.addEventListener("click", () => {
    void flushCurrentSegment("manual");
  });
  els.openFloatWindow.addEventListener("click", () => {
    void openFloatWindow({ focusWindow: true });
  });
  els.clearTranscript.addEventListener("click", clearTranscript);
  els.runTts.addEventListener("click", runTTS);
  els.runKwsFile.addEventListener("click", runKWSFromFile);
  els.runKwsLast.addEventListener("click", runKWSFromLastSegment);
  els.avatarUpload.addEventListener("change", onAvatarSelected);
  els.resetAvatar.addEventListener("click", resetAvatar);
}

async function refreshStatuses() {
  const [asr, vad, tts, kws] = await Promise.all([
    fetchJSON("/api/voice/asr/status"),
    fetchJSON("/api/voice/vad/status"),
    fetchJSON("/api/voice/tts/status"),
    fetchJSON("/api/voice/kws/status"),
  ]);

  state.statuses.asr = asr;
  state.statuses.vad = vad;
  state.statuses.tts = tts;
  state.statuses.kws = kws;

  paintStatus(els.asrStatus, els.asrStatusDetail, asr);
  paintStatus(els.vadStatus, els.vadStatusDetail, vad);
  paintStatus(els.ttsStatus, els.ttsStatusDetail, tts);
  paintStatus(els.kwsStatus, els.kwsStatusDetail, kws);

  if (!state.capture.active) {
    setCaptureMode(isVADReady() ? "vad" : "fixed");
  }
}

function paintStatus(labelEl, detailEl, payload) {
  labelEl.textContent = payload.status || "unknown";
  detailEl.textContent = payload.error || (payload.ready ? "ready" : "");
}

function isVADReady() {
  return Boolean(state.statuses.vad?.ready && state.statuses.vad?.status === "ready");
}

function setCaptureMode(mode) {
  state.capture.mode = mode === "vad" ? "vad" : "fixed";
  els.segmentLength.textContent = state.capture.mode === "vad"
    ? "VAD 自动分段"
    : `固定 ${SEGMENT_MS / 1000} 秒`;
  updateCaptureMetrics();
}

function popupFeatures() {
  const width = 280;
  const height = 220;
  const left = Math.max(window.screenX + window.outerWidth - width - 40, 0);
  const top = Math.max(window.screenY + 48, 0);

  return [
    `width=${width}`,
    `height=${height}`,
    `left=${left}`,
    `top=${top}`,
    "resizable=yes",
    "scrollbars=no",
    "toolbar=no",
    "menubar=no",
    "location=no",
    "status=no",
  ].join(",");
}

async function openFloatWindow({ focusWindow = false } = {}) {
  if (state.companionWindow && !state.companionWindow.closed) {
    if (focusWindow && typeof state.companionWindow.focus === "function") {
      state.companionWindow.focus();
    }
    publishFloatState();
    return state.companionWindow;
  }

  if ("documentPictureInPicture" in window) {
    try {
      const pipWindow = await window.documentPictureInPicture.requestWindow({
        width: 280,
        height: 220,
        disallowReturnToOpener: true,
      });
      state.companionWindow = pipWindow;
      state.companionMode = "pip";
      installMinimalCompanionDocument(pipWindow);
      pipWindow.addEventListener("pagehide", () => {
        if (state.companionWindow === pipWindow) {
          state.companionWindow = null;
          state.companionMode = "none";
        }
      }, { once: true });
      publishFloatState();
      return pipWindow;
    } catch (error) {
      logEvent(`打开 PiP 小窗失败：${error.message}`);
      return null;
    }
  }

  state.companionWindow = window.open("", "voice-float-window", popupFeatures());
  if (!state.companionWindow) {
    if (!state.popupBlockedNotified) {
      state.popupBlockedNotified = true;
      logEvent("浏览器拦截了伴侣窗口，请点击按钮重新打开。");
    }
    return null;
  }

  state.popupBlockedNotified = false;
  state.companionMode = "popup";
  state.companionWindow.location.replace("/web/companion.html?preview=1");
  if (focusWindow && typeof state.companionWindow.focus === "function") {
    state.companionWindow.focus();
  }
  publishFloatState();
  return state.companionWindow;
}

async function startDesktopCapture() {
  if (state.capture.active) {
    return;
  }
  if (!AudioContextCtor) {
    logEvent("当前浏览器不支持 Web Audio API。");
    return;
  }

  await openFloatWindow();

  try {
    await refreshStatuses();
  } catch (error) {
    logEvent(`刷新组件状态失败：${error.message}`);
  }

  try {
    const stream = await navigator.mediaDevices.getDisplayMedia({
      video: true,
      audio: {
        echoCancellation: false,
        noiseSuppression: false,
        autoGainControl: false,
      },
    });

    const audioTracks = stream.getAudioTracks();
    if (!audioTracks.length) {
      stream.getTracks().forEach((track) => track.stop());
      throw new Error("没有拿到桌面音频轨道，请重新共享并勾选“共享音频”。");
    }

    const audioContext = new AudioContextCtor();
    const source = audioContext.createMediaStreamSource(stream);
    const processor = audioContext.createScriptProcessor(4096, 1, 1);
    const silentGain = audioContext.createGain();
    silentGain.gain.value = 0;

    resetCaptureBuffers();
    setCaptureMode(isVADReady() ? "vad" : "fixed");
    state.capture.active = true;
    state.capture.stream = stream;
    state.capture.audioContext = audioContext;
    state.capture.processor = processor;
    state.capture.source = source;
    state.capture.silentGain = silentGain;

    if (state.capture.mode === "vad") {
      try {
        await resetVADOnServer({ silent: true });
      } catch (error) {
        await fallbackToFixedMode(error);
      }
    } else {
      ensureFixedFlushTimer();
    }

    processor.onaudioprocess = (event) => {
      const input = event.inputBuffer.getChannelData(0);
      const downsampled = downsampleBuffer(input, audioContext.sampleRate, SAMPLE_RATE);
      if (!downsampled.length) {
        return;
      }

      const pcm = floatToInt16(downsampled);
      handleIncomingPCM(pcm);
    };

    source.connect(processor);
    processor.connect(silentGain);
    silentGain.connect(audioContext.destination);

    updateCaptureUI();
    logEvent(state.capture.mode === "vad"
      ? "开始共享桌面音频，当前使用 VAD 自动分段识别。"
      : `开始共享桌面音频，当前使用固定 ${SEGMENT_MS / 1000} 秒分段识别。`);

    for (const track of stream.getTracks()) {
      track.addEventListener("ended", () => {
        if (state.capture.active) {
          void stopDesktopCapture({ flush: true });
        }
      }, { once: true });
    }
  } catch (error) {
    logEvent(`启动失败：${error.message}`);
  }
}

function handleIncomingPCM(pcm) {
  if (!state.capture.active || !pcm.length) {
    return;
  }

  if (state.capture.mode === "vad") {
    queueVADChunk(pcm);
    return;
  }

  state.capture.fixedChunks.push(pcm);
  state.capture.fixedSampleCount += pcm.length;
  updateCaptureMetrics();
}

function queueVADChunk(pcm) {
  const copy = pcm.slice();
  state.capture.vadChain = state.capture.vadChain
    .then(() => processVADChunk(copy))
    .catch((error) => fallbackToFixedMode(error));
}

async function processVADChunk(pcm) {
  if (!state.capture.active || state.capture.mode !== "vad") {
    return;
  }

  const response = await fetchJSON("/api/voice/vad", {
    method: "POST",
    body: JSON.stringify({
      audioBase64: encodePCMChunksBase64([pcm], pcm.length),
      mimeType: "audio/pcm;codecs=pcm_s16le",
      sampleRate: SAMPLE_RATE,
      inputDeviceLabel: "desktop-audio",
    }),
  });

  if (!state.capture.active || state.capture.mode !== "vad") {
    return;
  }

  await applyVADResult(pcm, response);
}

async function applyVADResult(pcm, result) {
  const vad = state.capture.vad;
  const wasInSpeech = vad.inSpeech;
  const isSpeech = Boolean(result.isSpeech);
  const isFinal = Boolean(result.isFinal);

  if (isSpeech && !wasInSpeech) {
    vad.activeChunks = cloneChunkList(vad.recentChunks);
    vad.activeSampleCount = vad.recentSampleCount;
    vad.activeSpeechId = Number(result.speechId || vad.activeSpeechId || 0) || Date.now();
    appendVADActiveChunk(pcm);
    logEvent("VAD 检测到语音，开始新的分段。");
  } else if (isSpeech || wasInSpeech) {
    appendVADActiveChunk(pcm);
  }

  pushRecentChunk(pcm);
  vad.inSpeech = isSpeech;
  updateCaptureMetrics();

  if (!isSpeech && wasInSpeech && isFinal) {
    await flushVADSegment("vad");
  }
}

function appendVADActiveChunk(pcm) {
  state.capture.vad.activeChunks.push(pcm);
  state.capture.vad.activeSampleCount += pcm.length;
}

function pushRecentChunk(pcm) {
  const vad = state.capture.vad;
  vad.recentChunks.push(pcm);
  vad.recentSampleCount += pcm.length;

  while (vad.recentSampleCount > PRE_ROLL_SAMPLES && vad.recentChunks.length > 1) {
    const removed = vad.recentChunks.shift();
    vad.recentSampleCount -= removed.length;
  }
}

async function fallbackToFixedMode(error) {
  if (state.capture.mode !== "vad") {
    return;
  }

  const carryChunks = cloneChunkList(state.capture.vad.activeChunks);
  const carrySamples = state.capture.vad.activeSampleCount;
  resetVADLocalState();
  setCaptureMode("fixed");
  state.capture.fixedChunks = carryChunks;
  state.capture.fixedSampleCount = carrySamples;
  ensureFixedFlushTimer();
  updateCaptureMetrics();
  logEvent(`VAD 不可用，已切换到固定 ${SEGMENT_MS / 1000} 秒分段：${error.message}`);
}

function ensureFixedFlushTimer() {
  if (state.capture.flushTimer || state.capture.mode !== "fixed") {
    return;
  }
  state.capture.flushTimer = window.setInterval(() => {
    void flushCurrentSegment("auto");
  }, SEGMENT_MS);
}

function clearFixedFlushTimer() {
  if (!state.capture.flushTimer) {
    return;
  }
  window.clearInterval(state.capture.flushTimer);
  state.capture.flushTimer = null;
}

async function stopDesktopCapture({ flush }) {
  if (!state.capture.active) {
    return;
  }

  const snapshot = {
    audioContext: state.capture.audioContext,
    processor: state.capture.processor,
    source: state.capture.source,
    silentGain: state.capture.silentGain,
    stream: state.capture.stream,
  };

  clearFixedFlushTimer();
  snapshot.processor?.disconnect();
  snapshot.source?.disconnect();
  snapshot.silentGain?.disconnect();
  snapshot.stream?.getTracks().forEach((track) => track.stop());

  await state.capture.vadChain.catch(() => {});

  if (flush) {
    await flushCurrentSegment("final");
  }

  state.capture.active = false;
  if (snapshot.audioContext) {
    await snapshot.audioContext.close();
  }

  resetCaptureRuntime();
  try {
    await resetVADOnServer({ silent: true });
  } catch (error) {
    logEvent(`重置 VAD 失败：${error.message}`);
  }

  updateCaptureUI();
  updateCaptureMetrics();
  logEvent("桌面音频采集已停止。");
}

function resetCaptureRuntime() {
  state.capture.stream = null;
  state.capture.audioContext = null;
  state.capture.processor = null;
  state.capture.source = null;
  state.capture.silentGain = null;
  state.capture.requestChain = Promise.resolve();
  state.capture.vadChain = Promise.resolve();
  resetCaptureBuffers();
  setCaptureMode(isVADReady() ? "vad" : "fixed");
}

function resetCaptureBuffers() {
  clearFixedFlushTimer();
  state.capture.fixedChunks = [];
  state.capture.fixedSampleCount = 0;
  resetVADLocalState();
}

function resetVADLocalState() {
  state.capture.vad.recentChunks = [];
  state.capture.vad.recentSampleCount = 0;
  state.capture.vad.activeChunks = [];
  state.capture.vad.activeSampleCount = 0;
  state.capture.vad.inSpeech = false;
  state.capture.vad.activeSpeechId = 0;
}

function updateCaptureUI() {
  els.captureState.textContent = state.capture.active ? "采集中" : "未采集";
  els.startCapture.disabled = state.capture.active;
  els.stopCapture.disabled = !state.capture.active;
  els.flushCapture.disabled = !state.capture.active;
  void pushUIState();
  publishFloatState();
}

function updateCaptureMetrics() {
  const currentSamples = state.capture.mode === "vad"
    ? state.capture.vad.activeSampleCount
    : state.capture.fixedSampleCount;
  const seconds = currentSamples / SAMPLE_RATE;

  els.captureSeconds.textContent = `${seconds.toFixed(1)} 秒`;
  els.segmentCount.textContent = String(state.capture.sentSegments);
  publishFloatState();
}

async function flushCurrentSegment(reason) {
  if (state.capture.mode === "vad") {
    await flushVADSegment(reason);
    return;
  }
  await flushFixedSegment(reason);
}

async function flushFixedSegment(reason) {
  if (!state.capture.fixedChunks.length || state.capture.fixedSampleCount < MIN_SEGMENT_SAMPLES) {
    if (reason === "manual") {
      logEvent("当前片段太短，跳过识别。");
    }
    return;
  }

  const chunks = state.capture.fixedChunks;
  const sampleCount = state.capture.fixedSampleCount;
  state.capture.fixedChunks = [];
  state.capture.fixedSampleCount = 0;
  updateCaptureMetrics();

  await submitSegment(chunks, sampleCount, reason);
}

async function flushVADSegment(reason) {
  if (!state.capture.vad.activeChunks.length || state.capture.vad.activeSampleCount < MIN_SEGMENT_SAMPLES) {
    if (reason === "manual") {
      logEvent("当前没有足够长的语音片段可提交。");
    }
    if (reason !== "vad") {
      resetVADLocalState();
      try {
        await resetVADOnServer({ silent: true });
      } catch (error) {
        logEvent(`重置 VAD 失败：${error.message}`);
      }
      updateCaptureMetrics();
    }
    return;
  }

  const chunks = state.capture.vad.activeChunks;
  const sampleCount = state.capture.vad.activeSampleCount;
  resetVADLocalState();
  updateCaptureMetrics();

  await submitSegment(chunks, sampleCount, reason);

  if (reason !== "vad") {
    try {
      await resetVADOnServer({ silent: true });
    } catch (error) {
      logEvent(`重置 VAD 失败：${error.message}`);
    }
  }
}

async function submitSegment(chunks, sampleCount, reason) {
  const audioBase64 = encodePCMChunksBase64(chunks, sampleCount);
  state.lastPCMBase64 = audioBase64;

  const segmentIndex = state.capture.sentSegments + 1;
  state.capture.sentSegments = segmentIndex;
  updateCaptureMetrics();

  state.capture.requestChain = state.capture.requestChain.then(async () => {
    logEvent(`发送第 ${segmentIndex} 段进行识别（${segmentReasonLabel(reason)}）。`);

    const response = await fetchJSON("/api/voice/asr", {
      method: "POST",
      body: JSON.stringify({
        audioBase64,
        mimeType: "audio/pcm;codecs=pcm_s16le",
        sampleRate: SAMPLE_RATE,
        inputDeviceLabel: "desktop-audio",
      }),
    });

    const text = String(response.text || "").trim();
    if (!text) {
      logEvent(`第 ${segmentIndex} 段没有识别结果。`);
      return;
    }

    state.transcripts.unshift({
      index: segmentIndex,
      time: new Date().toLocaleTimeString(),
      text,
    });
    renderTranscript();
    logEvent(`第 ${segmentIndex} 段识别完成：${text}`);
  }).catch((error) => {
    logEvent(`识别失败：${error.message}`);
  });

  await state.capture.requestChain;
}

function segmentReasonLabel(reason) {
  switch (reason) {
    case "vad":
      return "VAD 自动分段";
    case "manual":
      return "手动提交";
    case "final":
      return "停止前提交";
    default:
      return "固定时长分段";
  }
}

async function resetVADOnServer({ silent = false } = {}) {
  try {
    await fetchJSON("/api/voice/vad/reset", {
      method: "POST",
      body: JSON.stringify({}),
    });
  } catch (error) {
    if (!silent) {
      throw error;
    }
  }
}

function clearTranscript() {
  state.transcripts = [];
  state.lastPCMBase64 = "";
  state.capture.sentSegments = 0;
  resetCaptureBuffers();
  if (state.capture.active && state.capture.mode === "fixed") {
    ensureFixedFlushTimer();
  }

  renderTranscript();
  updateCaptureMetrics();

  els.eventLog.textContent = "";
  els.kwsResult.textContent = "等待测试";
  void resetUIState();
  void resetVADOnServer({ silent: true });
  publishFloatState();
}

function renderTranscript() {
  const latest = state.transcripts[0]?.text || "等待识别结果...";
  els.latestTranscript.textContent = latest;

  if (!state.transcripts.length) {
    els.transcriptList.innerHTML = '<div class="transcript-empty">识别结果会显示在这里。</div>';
    publishFloatState();
    return;
  }

  els.transcriptList.innerHTML = state.transcripts.map((item) => `
    <article class="transcript-item">
      <div class="transcript-meta">片段 ${item.index} · ${escapeHTML(item.time)}</div>
      <div>${escapeHTML(item.text)}</div>
    </article>
  `).join("");

  publishFloatState();
}

async function runTTS() {
  const text = els.ttsText.value.trim();
  if (!text) {
    logEvent("TTS 文本不能为空。");
    return;
  }

  try {
    const response = await fetch("/api/voice/tts", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ text }),
    });

    if (!response.ok) {
      const payload = await response.json().catch(() => ({ error: "tts request failed" }));
      throw new Error(payload.error || "tts request failed");
    }

    const blob = await response.blob();
    const url = URL.createObjectURL(blob);
    els.ttsAudio.src = url;
    await els.ttsAudio.play().catch(() => {});
    logEvent("TTS 合成完成。");
  } catch (error) {
    logEvent(`TTS 失败：${error.message}`);
  }
}

async function runKWSFromFile() {
  const file = els.wakeFile.files?.[0];
  if (!file) {
    els.kwsResult.textContent = "请先选择音频文件。";
    return;
  }

  try {
    const audioBase64 = await audioFileToPCMBase64(file);
    state.lastPCMBase64 = audioBase64;
    await runKWS(audioBase64, `文件：${file.name}`);
  } catch (error) {
    els.kwsResult.textContent = `检测失败：${error.message}`;
  }
}

async function runKWSFromLastSegment() {
  if (!state.lastPCMBase64) {
    els.kwsResult.textContent = "还没有最近片段，可以先做一次桌面识别或上传音频。";
    return;
  }

  await runKWS(state.lastPCMBase64, "最近片段");
}

async function runKWS(audioBase64, sourceLabel) {
  try {
    const payload = await fetchJSON("/api/voice/kws", {
      method: "POST",
      body: JSON.stringify({
        audioBase64,
        mimeType: "audio/pcm;codecs=pcm_s16le",
        sampleRate: SAMPLE_RATE,
        inputDeviceLabel: sourceLabel,
      }),
    });

    els.kwsResult.textContent = payload.detected
      ? `检测到唤醒词：${payload.keyword || "未返回标签"}`
      : "未检测到唤醒词";
    logEvent(`KWS 测试完成：${els.kwsResult.textContent}`);
  } catch (error) {
    els.kwsResult.textContent = `检测失败：${error.message}`;
    logEvent(`KWS 失败：${error.message}`);
  }
}

async function fetchJSON(url, options = {}) {
  const response = await fetch(url, {
    headers: {
      "Content-Type": "application/json",
      ...(options.headers || {}),
    },
    ...options,
  });

  const payload = await response.json().catch(() => ({}));
  if (!response.ok) {
    throw new Error(payload.error || `request failed: ${response.status}`);
  }
  return payload;
}

async function pushUIState() {
  try {
    await fetchJSON("/api/voice/ui/state", {
      method: "POST",
      body: JSON.stringify({
        captureActive: state.capture.active,
      }),
    });
  } catch (error) {
    console.warn("push ui state failed", error);
  }
}

async function resetUIState() {
  try {
    await fetchJSON("/api/voice/ui/reset", {
      method: "POST",
      body: JSON.stringify({}),
    });
  } catch (error) {
    console.warn("reset ui state failed", error);
  }
}

async function audioFileToPCMBase64(file) {
  const buffer = await file.arrayBuffer();
  const audioContext = new AudioContextCtor();

  try {
    const decoded = await audioContext.decodeAudioData(buffer.slice(0));
    const pcm = audioBufferToPCM(decoded, SAMPLE_RATE);
    return encodePCMChunksBase64([pcm], pcm.length);
  } finally {
    await audioContext.close();
  }
}

function audioBufferToPCM(audioBuffer, targetRate) {
  const channelData = audioBuffer.numberOfChannels > 1
    ? mergeChannels(audioBuffer)
    : audioBuffer.getChannelData(0);
  const downsampled = downsampleBuffer(channelData, audioBuffer.sampleRate, targetRate);
  return floatToInt16(downsampled);
}

function mergeChannels(audioBuffer) {
  const length = audioBuffer.length;
  const output = new Float32Array(length);

  for (let channelIndex = 0; channelIndex < audioBuffer.numberOfChannels; channelIndex += 1) {
    const input = audioBuffer.getChannelData(channelIndex);
    for (let i = 0; i < length; i += 1) {
      output[i] += input[i] / audioBuffer.numberOfChannels;
    }
  }

  return output;
}

function downsampleBuffer(source, inputRate, outputRate) {
  if (!source?.length) {
    return new Float32Array(0);
  }
  if (inputRate === outputRate) {
    return new Float32Array(source);
  }

  const ratio = inputRate / outputRate;
  const newLength = Math.max(1, Math.round(source.length / ratio));
  const output = new Float32Array(newLength);
  let offsetResult = 0;
  let offsetBuffer = 0;

  while (offsetResult < output.length) {
    const nextOffsetBuffer = Math.round((offsetResult + 1) * ratio);
    let accum = 0;
    let count = 0;

    for (let i = offsetBuffer; i < nextOffsetBuffer && i < source.length; i += 1) {
      accum += source[i];
      count += 1;
    }

    output[offsetResult] = count ? accum / count : 0;
    offsetResult += 1;
    offsetBuffer = nextOffsetBuffer;
  }

  return output;
}

function floatToInt16(float32Array) {
  const out = new Int16Array(float32Array.length);

  for (let i = 0; i < float32Array.length; i += 1) {
    const sample = Math.max(-1, Math.min(1, float32Array[i]));
    out[i] = sample < 0 ? sample * 0x8000 : sample * 0x7fff;
  }

  return out;
}

function encodePCMChunksBase64(chunks, sampleCount) {
  const bytes = new Uint8Array(sampleCount * 2);
  let offset = 0;

  for (const chunk of chunks) {
    bytes.set(new Uint8Array(chunk.buffer, chunk.byteOffset, chunk.byteLength), offset);
    offset += chunk.byteLength;
  }

  return uint8ToBase64(bytes);
}

function uint8ToBase64(uint8Array) {
  const step = 0x8000;
  let binary = "";

  for (let i = 0; i < uint8Array.length; i += step) {
    binary += String.fromCharCode(...uint8Array.subarray(i, i + step));
  }

  return btoa(binary);
}

function cloneChunkList(chunks) {
  return chunks.map((chunk) => chunk.slice());
}

function logEvent(message) {
  const timestamp = new Date().toLocaleTimeString();
  const previous = els.eventLog.textContent.trim();
  els.eventLog.textContent = previous
    ? `[${timestamp}] ${message}\n${previous}`
    : `[${timestamp}] ${message}`;
  publishFloatState();
}

function onAvatarSelected(event) {
  const file = event.target.files?.[0];
  if (!file) {
    return;
  }

  const reader = new FileReader();
  reader.onload = () => {
    const dataUrl = typeof reader.result === "string" ? reader.result : DEFAULT_AVATAR;
    localStorage.setItem(AVATAR_STORAGE_KEY, dataUrl);
    applyAvatar(dataUrl);
    channel.postMessage({ type: "avatar", src: dataUrl });
  };
  reader.readAsDataURL(file);
}

function restoreAvatar() {
  applyAvatar(localStorage.getItem(AVATAR_STORAGE_KEY) || DEFAULT_AVATAR);
}

function resetAvatar() {
  localStorage.removeItem(AVATAR_STORAGE_KEY);
  els.avatarUpload.value = "";
  applyAvatar(DEFAULT_AVATAR);
  channel.postMessage({ type: "avatar", src: DEFAULT_AVATAR });
}

function applyAvatar(src) {
  els.avatarPreview.src = src;
}

function publishFloatState() {
  channel.postMessage({
    type: "state",
    state: {
      latestTranscript: state.transcripts[0]?.text || "等待识别结果...",
      transcripts: state.transcripts.slice(0, 6),
      statusText: state.capture.active ? "正在监听桌面音频" : "待命",
    },
  });
}

function installMinimalCompanionDocument(targetWindow) {
  const doc = targetWindow.document;
  const cssURL = `${window.location.origin}/web/companion.css`;
  const jsURL = `${window.location.origin}/web/companion.js`;
  const imageURL = `${window.location.origin}/web/companion-girl.svg`;

  doc.open();
  doc.write(`<!doctype html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Voice Companion</title>
  <link rel="stylesheet" href="${cssURL}">
</head>
<body>
  <main class="companion-shell pip-shell">
    <div id="status-chip" class="status-chip">
      <span class="status-dot"></span>
      <span id="status-text" class="status-text">待命</span>
    </div>

    <section class="bubble-stack">
      <section id="speech-bubble" class="speech-bubble">
        <p id="latest-transcript" class="latest-transcript">等待桌面音频识别结果...</p>
      </section>
    </section>

    <section class="character-stage">
      <div class="character-shadow"></div>
      <img id="character-image" class="character-image" src="${imageURL}" alt="桌面伴侣角色">
    </section>
  </main>
  <script type="module" src="${jsURL}"><\/script>
</body>
</html>`);
  doc.close();
}

function installCompanionDocument(targetWindow) {
  const doc = targetWindow.document;
  const cssURL = `${window.location.origin}/web/companion.css`;
  const jsURL = `${window.location.origin}/web/companion.js`;
  const imageURL = `${window.location.origin}/web/companion-girl.svg`;

  doc.open();
  doc.write(`<!doctype html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Voice Companion</title>
  <link rel="stylesheet" href="${cssURL}">
</head>
<body>
  <main class="companion-shell compact hide-history pip-shell">
    <div id="companion-toolbar" class="companion-toolbar">
      <button id="compact-toggle" class="tool-button" type="button" title="切换紧凑模式">Wide</button>
      <button id="resize-smaller" class="tool-button" type="button" title="缩小">-</button>
      <button id="resize-larger" class="tool-button" type="button" title="放大">+</button>
      <button id="history-toggle" class="tool-button" type="button" title="显示历史">List</button>
    </div>

    <section class="bubble-stack">
      <div id="status-chip" class="status-chip">
        <span class="status-dot"></span>
        <span id="status-text">待命</span>
      </div>

      <section id="speech-bubble" class="speech-bubble">
        <p id="latest-transcript" class="latest-transcript">等待桌面音频识别结果...</p>
      </section>

      <section id="history-panel" class="history-panel">
        <div class="history-head">
          <span>Recent</span>
          <span id="wake-text" class="wake-text">未触发唤醒词</span>
        </div>
        <div id="history-list" class="history-list">
          <div class="history-empty">暂无识别内容</div>
        </div>
      </section>
    </section>

    <section class="character-stage">
      <div class="character-shadow"></div>
      <img id="character-image" class="character-image" src="${imageURL}" alt="桌面伴侣角色">
    </section>
  </main>
  <script type="module" src="${jsURL}"><\/script>
</body>
</html>`);
  doc.close();
}

function escapeHTML(value) {
  return String(value)
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&#39;");
}
