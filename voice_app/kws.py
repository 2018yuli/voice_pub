import json
import os
import threading
from dataclasses import dataclass
from pathlib import Path
from typing import Optional

import numpy as np

from .audio import pcm16_to_float32
from .commands import run_command
from .config import AppConfig
from .status import ComponentState


DEFAULT_WAKEWORDS_TEXT = "x iǎo zh ù sh ǒu @小助手\ng uī z é zh ù sh ǒu @规则助手\n"


@dataclass
class KWSResult:
    detected: bool
    keyword: str = ""


class KWSService:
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

    def detect(self, pcm: bytes) -> KWSResult:
        client = self._ensure_client()
        try:
            result = client.detect(pcm)
            self._set_state(None)
            return result
        except Exception as exc:
            self._set_state(exc)
            raise

    def close(self) -> None:
        with self._lock:
            self._client = None

    def _ensure_client(self):
        with self._lock:
            if self._client is None:
                self._client = create_kws_client(self._cfg)
            return self._client

    def _set_state(self, err: Optional[Exception]) -> None:
        with self._lock:
            self._state.ready = err is None
            self._state.error = "" if err is None else str(err)


class CommandKWSClient:
    def __init__(self, command: str) -> None:
        self._command = command

    def detect(self, pcm: bytes) -> KWSResult:
        result = run_command(self._command, pcm)
        text = result.text
        try:
            payload = json.loads(text or "{}")
            return KWSResult(bool(payload.get("detected")), str(payload.get("keyword", "")).strip())
        except json.JSONDecodeError:
            return KWSResult(bool(text), text)


class SherpaKWSClient:
    def __init__(self, cfg: AppConfig) -> None:
        import sherpa_onnx

        self._spotter = create_sherpa_keyword_spotter(sherpa_onnx, cfg)

    def detect(self, pcm: bytes) -> KWSResult:
        samples = pcm16_to_float32(pcm)
        tail = np.zeros(int(0.66 * 16000), dtype=np.float32)
        stream = self._spotter.create_stream()
        stream.accept_waveform(16000, samples)
        stream.accept_waveform(16000, tail)
        stream.input_finished()
        while self._spotter.is_ready(stream):
            self._spotter.decode_stream(stream)
            keyword = self._spotter.get_result(stream)
            if keyword:
                self._spotter.reset_stream(stream)
                return KWSResult(True, str(keyword).strip())
        return KWSResult(False, "")


def create_kws_client(cfg: AppConfig):
    if cfg.kws_provider.lower() == "command":
        return CommandKWSClient(cfg.kws_command)
    return SherpaKWSClient(cfg)


def create_sherpa_keyword_spotter(sherpa_onnx, cfg: AppConfig):
    base = Path(os.environ.get("KWS_MODEL_DIR") or cfg.models_dir) / "sherpa-onnx-kws-zipformer-wenetspeech-3.3M-2024-01-01-mobile"
    return sherpa_onnx.KeywordSpotter(
        tokens=str(Path(os.environ.get("KWS_TOKENS_PATH") or base / "tokens.txt")),
        encoder=str(Path(os.environ.get("KWS_ENCODER_PATH") or base / "encoder-epoch-12-avg-2-chunk-16-left-64.int8.onnx")),
        decoder=str(Path(os.environ.get("KWS_DECODER_PATH") or base / "decoder-epoch-12-avg-2-chunk-16-left-64.onnx")),
        joiner=str(Path(os.environ.get("KWS_JOINER_PATH") or base / "joiner-epoch-12-avg-2-chunk-16-left-64.int8.onnx")),
        num_threads=cfg.num_threads,
        keywords_file=str(Path(os.environ.get("KWS_KEYWORDS_FILE") or ensure_wakewords_file(cfg))),
        provider=cfg.provider,
    )


def ensure_wakewords_file(cfg: AppConfig) -> Path:
    path = cfg.data_dir / "voice-wakewords.txt"
    path.parent.mkdir(parents=True, exist_ok=True)
    if not path.exists():
        path.write_text(DEFAULT_WAKEWORDS_TEXT, encoding="utf-8")
    return path
