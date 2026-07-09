import json
import os
import threading
from dataclasses import dataclass
from pathlib import Path
from typing import Optional

from .audio import pcm16_to_float32
from .commands import run_command
from .config import AppConfig
from .status import ComponentState


@dataclass
class VADResult:
    is_speech: bool
    start_time: float = 0.0
    end_time: float = 0.0
    speech_id: int = 0
    is_final: bool = False


class VADService:
    def __init__(self, cfg: AppConfig) -> None:
        self._cfg = cfg
        self._client = None
        self._state = ComponentState(enabled=True)
        self._lock = threading.RLock()

    def warm(self) -> None:
        try:
            self._ensure_client()
            self._set_state(None)
        except Exception as exc:
            self._set_state(exc)

    def status(self) -> dict:
        with self._lock:
            return self._state.as_dict()

    def detect(self, pcm: bytes) -> VADResult:
        client = self._ensure_client()
        try:
            result = client.detect(pcm)
            self._set_state(None)
            return result
        except Exception as exc:
            self._set_state(exc)
            raise

    def reset(self) -> None:
        client = self._ensure_client()
        try:
            client.reset()
            self._set_state(None)
        except Exception as exc:
            self._set_state(exc)
            raise

    def close(self) -> None:
        with self._lock:
            self._client = None

    def _ensure_client(self):
        with self._lock:
            if self._client is None:
                self._client = create_vad_client(self._cfg)
            return self._client

    def _set_state(self, err: Optional[Exception]) -> None:
        with self._lock:
            self._state.ready = err is None
            self._state.error = "" if err is None else str(err)


class CommandVADClient:
    def __init__(self, command: str) -> None:
        self._command = command

    def detect(self, pcm: bytes) -> VADResult:
        result = run_command(self._command, pcm)
        payload = json.loads(result.text or "{}")
        return VADResult(
            is_speech=bool(payload.get("isSpeech", payload.get("is_speech", False))),
            start_time=float(payload.get("startTime", payload.get("start_time", 0.0))),
            end_time=float(payload.get("endTime", payload.get("end_time", 0.0))),
            speech_id=int(payload.get("speechId", payload.get("speech_id", 0))),
            is_final=bool(payload.get("isFinal", payload.get("is_final", False))),
        )

    def reset(self) -> None:
        return None


class SherpaVADClient:
    def __init__(self, cfg: AppConfig) -> None:
        import sherpa_onnx

        self._cfg = cfg
        self._sherpa_onnx = sherpa_onnx
        self._speech_id = 0
        self._in_speech = False
        self._elapsed_samples = 0
        self._reset_detector()

    def detect(self, pcm: bytes) -> VADResult:
        samples = pcm16_to_float32(pcm)
        start_time = self._elapsed_samples / 16000.0
        self._elapsed_samples += len(samples)

        self._detector.accept_waveform(samples)
        current_speech = bool(self._detector.is_speech_detected())
        segment_ready = not self._detector.empty()
        result = VADResult(
            is_speech=current_speech,
            start_time=start_time,
            end_time=self._elapsed_samples / 16000.0,
            speech_id=self._speech_id,
            is_final=False,
        )

        if current_speech and not self._in_speech:
            self._speech_id += 1
            result.speech_id = self._speech_id
        elif self._in_speech:
            result.speech_id = self._speech_id

        if segment_ready:
            segment = self._detector.front
            duration = len(segment.samples) / 16000.0
            self._detector.pop()
            result.is_speech = False
            result.start_time = max(0.0, result.end_time - duration)
            result.speech_id = self._speech_id
            result.is_final = True

        self._in_speech = current_speech and not result.is_final
        return result

    def reset(self) -> None:
        self._speech_id = 0
        self._in_speech = False
        self._elapsed_samples = 0
        self._reset_detector()

    def _reset_detector(self) -> None:
        self._detector = create_sherpa_vad(self._sherpa_onnx, self._cfg)


def create_vad_client(cfg: AppConfig):
    if cfg.vad_provider.lower() == "command":
        return CommandVADClient(cfg.vad_command)
    return SherpaVADClient(cfg)


def create_sherpa_vad(sherpa_onnx, cfg: AppConfig):
    config = sherpa_onnx.VadModelConfig()
    model_dir = default_vad_model_dir(cfg)
    model_type = (os.environ.get("VAD_MODEL_TYPE") or cfg.vad_model_type).strip().lower()
    config.sample_rate = 16000
    config.num_threads = cfg.num_threads
    config.provider = cfg.provider

    if model_type == "silero":
        config.silero_vad.model = str(Path(os.environ.get("VAD_MODEL_PATH") or model_dir / "silero_vad.onnx"))
    else:
        config.ten_vad.model = str(Path(os.environ.get("VAD_MODEL_PATH") or model_dir / "ten-vad.onnx"))

    if not config.validate():
        raise RuntimeError("invalid VAD config")
    return sherpa_onnx.VoiceActivityDetector(config, buffer_size_in_seconds=30)


def default_vad_model_dir(cfg: AppConfig) -> Path:
    for path in (cfg.models_dir / "vad", cfg.models_dir):
        if path.is_dir():
            return path
    return cfg.models_dir
