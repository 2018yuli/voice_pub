import logging
import threading
import time
from pathlib import Path

from flask import Flask, jsonify, request, send_file, send_from_directory
from werkzeug.exceptions import HTTPException

from .asr import ASRService
from .audio import boost_pcm16_audio, decode_pcm_base64, encode_pcm16_wav, require_16k
from .config import AppConfig
from .errors import APIError
from .kws import KWSService
from .memory import RecentVoiceStore, RuntimeUIState, is_safe_audio_id, iso, normalize_audio_id, tts_cache_dir
from .tts import TTSService
from .vad import VADService


def create_app(cfg: AppConfig) -> Flask:
    app = Flask(__name__, static_folder=None)
    logging.basicConfig(level=logging.INFO, format="%(asctime)s %(levelname)s %(message)s")
    web_dir = Path(__file__).resolve().parent.parent / "web"

    asr = ASRService(cfg)
    kws = KWSService(cfg)
    tts = TTSService(cfg)
    vad = VADService(cfg)
    recent = RecentVoiceStore(cfg.memory_seconds)
    ui_state = RuntimeUIState()

    for service in (asr, kws, tts, vad):
        threading.Thread(target=service.warm, daemon=True).start()

    app.config["voice_services"] = (asr, kws, tts, vad)

    @app.before_request
    def start_timer():
        request._start_time = time.time()

    @app.after_request
    def log_request(response):
        elapsed = int((time.time() - getattr(request, "_start_time", time.time())) * 1000)
        app.logger.info("%s %s %sms", request.method, request.path, elapsed)
        return response

    @app.errorhandler(APIError)
    def handle_api_error(exc: APIError):
        return jsonify({"error": exc.message}), exc.status_code

    @app.errorhandler(HTTPException)
    def handle_http_error(exc: HTTPException):
        return jsonify({"error": exc.description}), exc.code or 500

    @app.errorhandler(Exception)
    def handle_unexpected_error(exc: Exception):
        app.logger.exception("request failed")
        return jsonify({"error": str(exc)}), 500

    @app.get("/api/healthz")
    def healthz():
        return jsonify({"ok": True, "modelsDir": str(cfg.models_dir), "dataDir": str(cfg.data_dir)})

    @app.get("/api/voice/asr/status")
    def asr_status():
        return jsonify(asr.status())

    @app.post("/api/voice/asr")
    def voice_asr():
        payload = request.get_json(force=True, silent=False) or {}
        require_16k(int(payload.get("sampleRate") or 0))
        pcm = decode_pcm_base64(payload.get("audioBase64", ""))
        text = asr.transcribe(pcm, hotwords=payload.get("hotwords") or [])
        recent.add_transcript(16000, pcm, text, str(payload.get("inputDeviceLabel") or ""))
        return jsonify({"text": text.strip(), "mimeType": payload.get("mimeType", "")})

    @app.get("/api/voice/kws/status")
    def kws_status():
        return jsonify(kws.status())

    @app.post("/api/voice/kws")
    def voice_kws():
        payload = request.get_json(force=True, silent=False) or {}
        require_16k(int(payload.get("sampleRate") or 0))
        pcm = decode_pcm_base64(payload.get("audioBase64", ""))
        result = kws.detect(pcm)
        if result.detected:
            recent.add_wake_hit(result.keyword, 0, str(payload.get("inputDeviceLabel") or ""))
        return jsonify({"detected": result.detected, "keyword": result.keyword.strip(), "mimeType": payload.get("mimeType", "")})

    @app.get("/api/voice/tts/status")
    def tts_status():
        return jsonify(tts.status())

    @app.post("/api/voice/tts")
    def voice_tts():
        payload = request.get_json(force=True, silent=False) or {}
        text = str(payload.get("text") or "").strip()
        if not text:
            raise APIError(400, "text is required")
        wav, _, _ = synthesize_and_cache(cfg, tts, text)
        return send_bytes(wav, "audio/wav")

    @app.get("/api/voice/audio/<audio_id>")
    def voice_audio(audio_id: str):
        if not is_safe_audio_id(audio_id):
            raise APIError(404, "invalid audio id")
        path = tts_cache_dir(cfg.data_dir) / f"{audio_id}.wav"
        if not path.is_file() or path.stat().st_size == 0:
            raise APIError(404, "audio not found")
        return send_file(path, mimetype="audio/wav", max_age=0)

    @app.get("/api/voice/vad/status")
    def vad_status():
        return jsonify(vad.status())

    @app.post("/api/voice/vad")
    def voice_vad():
        payload = request.get_json(force=True, silent=False) or {}
        require_16k(int(payload.get("sampleRate") or 0))
        pcm = decode_pcm_base64(payload.get("audioBase64", ""))
        result = vad.detect(pcm)
        return jsonify(
            {
                "isSpeech": result.is_speech,
                "startTime": result.start_time,
                "endTime": result.end_time,
                "speechId": result.speech_id,
                "isFinal": result.is_final,
                "mimeType": payload.get("mimeType", ""),
            }
        )

    @app.post("/api/voice/vad/reset")
    def vad_reset():
        vad.reset()
        return jsonify({"ok": True})

    @app.route("/api/voice/ui/state", methods=["GET", "POST"])
    def ui_state_route():
        if request.method == "POST":
            payload = request.get_json(force=True, silent=True) or {}
            ui_state.set_capture_active(bool(payload.get("captureActive")))
        return jsonify(current_ui_state(cfg, recent, ui_state))

    @app.post("/api/voice/ui/reset")
    def ui_reset():
        recent.clear()
        return jsonify(current_ui_state(cfg, recent, ui_state))

    @app.route("/mcp", defaults={"path": ""})
    @app.route("/mcp/<path:path>")
    def mcp_not_enabled(path: str):
        raise APIError(404, "mcp is not enabled in the Flask runtime")

    @app.get("/")
    def index():
        return send_from_directory(web_dir, "index.html")

    @app.get("/web/<path:path>")
    def web_asset(path: str):
        return send_from_directory(web_dir, path)

    return app


def synthesize_and_cache(cfg: AppConfig, tts: TTSService, text: str):
    audio = tts.synthesize(text)
    pcm = boost_pcm16_audio(audio.pcm)
    wav = encode_pcm16_wav(pcm, audio.sample_rate, audio.channels, audio.sample_width)
    audio_id = normalize_audio_id(text)
    cache_dir = tts_cache_dir(cfg.data_dir)
    cache_dir.mkdir(parents=True, exist_ok=True)
    path = cache_dir / f"{audio_id}.wav"
    path.write_bytes(wav)
    return wav, audio_id, str(path)


def current_ui_state(cfg: AppConfig, recent: RecentVoiceStore, ui_state: RuntimeUIState) -> dict:
    transcripts = recent.recent_transcripts(cfg.memory_seconds)
    latest_first = list(reversed(transcripts))[:6]
    wake_hits = recent.recent_wake_hits(cfg.memory_seconds)
    capture_active, updated_at = ui_state.snapshot()
    payload = {
        "captureActive": capture_active,
        "latestTranscript": latest_first[0]["text"] if latest_first else "",
        "transcripts": latest_first,
    }
    if updated_at:
        payload["captureUpdatedAt"] = iso(updated_at)
    if wake_hits:
        payload["lastWake"] = wake_hits[-1]
    return payload


def send_bytes(data: bytes, mimetype: str):
    from io import BytesIO

    response = send_file(BytesIO(data), mimetype=mimetype, max_age=0)
    response.headers["Cache-Control"] = "no-store"
    return response
