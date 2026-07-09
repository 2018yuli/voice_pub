import os
import threading
import wave
from dataclasses import dataclass
from io import BytesIO
from pathlib import Path
from typing import Optional

from .audio import float32_to_pcm16
from .commands import run_command
from .config import AppConfig
from .status import ComponentState


@dataclass
class TTSAudio:
    pcm: bytes
    sample_rate: int
    channels: int = 1
    sample_width: int = 2


class TTSService:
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

    def synthesize(self, text: str) -> TTSAudio:
        client = self._ensure_client()
        try:
            audio = client.synthesize(text)
            self._set_state(None)
            return audio
        except Exception as exc:
            self._set_state(exc)
            raise

    def close(self) -> None:
        with self._lock:
            self._client = None

    def _ensure_client(self):
        with self._lock:
            if self._client is None:
                self._client = create_tts_client(self._cfg)
            return self._client

    def _set_state(self, err: Optional[Exception]) -> None:
        with self._lock:
            self._state.ready = err is None
            self._state.error = "" if err is None else str(err)


class CommandTTSClient:
    def __init__(self, command: str) -> None:
        self._command = command

    def synthesize(self, text: str) -> TTSAudio:
        result = run_command(self._command, text.encode("utf-8"))
        if result.stdout.startswith(b"RIFF"):
            with wave.open(BytesIO(result.stdout), "rb") as wav:
                if wav.getsampwidth() != 2:
                    raise RuntimeError(f"unsupported command TTS wav sample width: {wav.getsampwidth()}")
                return TTSAudio(
                    wav.readframes(wav.getnframes()),
                    wav.getframerate(),
                    wav.getnchannels(),
                    wav.getsampwidth(),
                )
        return TTSAudio(result.stdout, 24000)


class SherpaTTSClient:
    def __init__(self, cfg: AppConfig) -> None:
        import sherpa_onnx

        self._sherpa_onnx = sherpa_onnx
        self._tts = create_sherpa_tts(sherpa_onnx, cfg)
        self._sid = int(os.environ.get("VOICE_TTS_SID", "0"))
        self._speed = float(os.environ.get("VOICE_TTS_SPEED", "1.0"))

    def synthesize(self, text: str) -> TTSAudio:
        gen_config = self._sherpa_onnx.GenerationConfig()
        gen_config.sid = self._sid
        gen_config.speed = self._speed
        gen_config.silence_scale = float(os.environ.get("VOICE_TTS_SILENCE_SCALE", "0.2"))
        audio = self._tts.generate(text, gen_config)
        if len(audio.samples) == 0:
            raise RuntimeError("tts audio is empty")
        return TTSAudio(float32_to_pcm16(audio.samples), int(audio.sample_rate))


def create_tts_client(cfg: AppConfig):
    if cfg.tts_provider.lower() == "command":
        return CommandTTSClient(cfg.tts_command)
    return SherpaTTSClient(cfg)


def create_sherpa_tts(sherpa_onnx, cfg: AppConfig):
    if cfg.tts_model_type.lower() != "vits":
        raise RuntimeError(f"unsupported TTS model type: {cfg.tts_model_type}")

    base_name = cfg.tts_model_name.replace("_", "-", 1)
    if cfg.tts_model_name == "vits_melo_tts_zh_en":
        base_name = "vits-melo-tts-zh_en"
    base = Path(os.environ.get("TTS_MODEL_DIR") or cfg.models_dir) / base_name

    rule_fsts = []
    for name in ("phone.fst", "date.fst", "number.fst"):
        path = base / name
        if path.exists():
            rule_fsts.append(str(path))

    tts_config = sherpa_onnx.OfflineTtsConfig(
        model=sherpa_onnx.OfflineTtsModelConfig(
            vits=sherpa_onnx.OfflineTtsVitsModelConfig(
                model=str(Path(os.environ.get("TTS_MODEL_PATH") or base / "model.onnx")),
                lexicon=str(Path(os.environ.get("TTS_LEXICON_PATH") or base / "lexicon.txt")),
                data_dir=os.environ.get("TTS_DATA_DIR", ""),
                tokens=str(Path(os.environ.get("TTS_TOKENS_PATH") or base / "tokens.txt")),
            ),
            provider=cfg.provider,
            debug=False,
            num_threads=cfg.num_threads,
        ),
        rule_fsts=",".join(rule_fsts),
        max_num_sentences=int(os.environ.get("VOICE_TTS_MAX_SENTENCES", "1")),
    )
    if not tts_config.validate():
        raise RuntimeError("invalid TTS config")
    return sherpa_onnx.OfflineTts(tts_config)
