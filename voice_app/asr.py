import os
import threading
from pathlib import Path
from typing import Optional

from .audio import pcm16_to_float32
from .commands import run_command
from .config import AppConfig, has_any_env
from .status import ComponentState


class ASRService:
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

    def transcribe(self, pcm: bytes, hotwords=None) -> str:
        client = self._ensure_client()
        try:
            text = client.transcribe(pcm, hotwords=hotwords or [])
            self._set_state(None)
            return (text or "").strip()
        except Exception as exc:
            self._set_state(exc)
            raise

    def close(self) -> None:
        with self._lock:
            close = getattr(self._client, "close", None)
            if callable(close):
                close()
            self._client = None

    def _ensure_client(self):
        with self._lock:
            if self._client is None:
                self._client = create_asr_client(self._cfg)
            return self._client

    def _set_state(self, err: Optional[Exception]) -> None:
        with self._lock:
            self._state.ready = err is None
            self._state.error = "" if err is None else str(err)


class CommandASRClient:
    def __init__(self, command: str) -> None:
        self._command = command

    def transcribe(self, pcm: bytes, hotwords=None) -> str:
        result = run_command(self._command, pcm)
        return result.text


class SherpaASRClient:
    def __init__(self, cfg: AppConfig) -> None:
        import sherpa_onnx

        self._recognizer = create_sherpa_recognizer(sherpa_onnx, cfg)

    def transcribe(self, pcm: bytes, hotwords=None) -> str:
        samples = pcm16_to_float32(pcm)
        stream = self._recognizer.create_stream()
        stream.accept_waveform(16000, samples)
        self._recognizer.decode_stream(stream)
        return getattr(stream.result, "text", "")


def create_asr_client(cfg: AppConfig):
    if cfg.asr_provider.lower() == "command":
        return CommandASRClient(cfg.asr_command)
    return SherpaASRClient(cfg)


def create_sherpa_recognizer(sherpa_onnx, cfg: AppConfig):
    model_name = normalize_asr_model_name(cfg.asr_model)
    model_dir = Path(os.environ.get("ASR_MODEL_DIR") or cfg.models_dir)
    provider = cfg.provider
    num_threads = cfg.num_threads

    if has_any_env(["ASR_MODEL_PATH"]):
        model_path = os.environ["ASR_MODEL_PATH"]
        tokens = os.environ.get("ASR_TOKENS_PATH", "")
        return sherpa_onnx.OfflineRecognizer.from_paraformer(
            paraformer=model_path,
            tokens=tokens,
            num_threads=num_threads,
            sample_rate=16000,
            feature_dim=80,
            provider=provider,
        )

    if model_name == "funasr_nano_int8":
        base = model_dir / "csukuangfj" / "sherpa-onnx-funasr-nano-int8-2025-12-30"
        return sherpa_onnx.OfflineRecognizer.from_funasr_nano(
            encoder_adaptor=str(base / "encoder_adaptor.int8.onnx"),
            llm=str(base / "llm.int8.onnx"),
            embedding=str(base / "embedding.int8.onnx"),
            tokenizer=str(base / "Qwen3-0.6B"),
            num_threads=num_threads,
            provider=provider,
            debug=False,
            system_prompt=os.environ.get("ASR_SYSTEM_PROMPT", "You are a helpful assistant."),
            user_prompt=os.environ.get("ASR_USER_PROMPT", "语音转写:"),
            max_new_tokens=int(os.environ.get("ASR_MAX_NEW_TOKENS", "512")),
            temperature=float(os.environ.get("ASR_TEMPERATURE", "0.000001")),
            top_p=float(os.environ.get("ASR_TOP_P", "0.8")),
            seed=int(os.environ.get("ASR_SEED", "42")),
            language=os.environ.get("ASR_LANGUAGE", ""),
            itn=os.environ.get("ASR_ITN", "1") != "0",
            hotwords=os.environ.get("ASR_HOTWORDS", ""),
        )

    if model_name in ("sense_voice", "sense_voice_int8"):
        base = model_dir / "csukuangfj" / "sherpa-onnx-sense-voice-zh-en-ja-ko-yue-2024-07-17"
        model_file = "model.int8.onnx" if model_name.endswith("_int8") else "model.onnx"
        return sherpa_onnx.OfflineRecognizer.from_sense_voice(
            model=str(base / model_file),
            tokens=str(base / "tokens.txt"),
            num_threads=num_threads,
            sample_rate=16000,
            feature_dim=80,
            decoding_method="greedy_search",
            provider=provider,
        )

    if model_name == "paraformer_zh_int8":
        base = model_dir / "csukuangfj" / "sherpa-onnx-paraformer-zh-int8-2025-10-07"
        return sherpa_onnx.OfflineRecognizer.from_paraformer(
            paraformer=str(base / "model.int8.onnx"),
            tokens=str(base / "tokens.txt"),
            num_threads=num_threads,
            sample_rate=16000,
            feature_dim=80,
            decoding_method="greedy_search",
            provider=provider,
        )

    if model_name == "zipformer_zh_en_2023_11_22_int8":
        base = model_dir / "k2-fsa" / "sherpa-onnx-zipformer-zh-en-2023-11-22"
        return sherpa_onnx.OfflineRecognizer.from_transducer(
            encoder=str(base / "encoder-epoch-34-avg-19.int8.onnx"),
            decoder=str(base / "decoder-epoch-34-avg-19.onnx"),
            joiner=str(base / "joiner-epoch-34-avg-19.int8.onnx"),
            tokens=str(base / "tokens.txt"),
            num_threads=num_threads,
            sample_rate=16000,
            feature_dim=80,
            decoding_method="greedy_search",
            provider=provider,
        )

    raise RuntimeError(f"unsupported ASR model: {cfg.asr_model}")


def normalize_asr_model_name(model_name: str) -> str:
    name = (model_name or "").strip().lower().replace("-", "_")
    aliases = {
        "": "funasr_nano_int8",
        "default": "funasr_nano_int8",
        "funasr_nano": "funasr_nano_int8",
        "sensevoice": "sense_voice",
        "paraformer": "paraformer_zh_int8",
        "paraformer_zh": "paraformer_zh_int8",
        "zipformer": "zipformer_zh_en_2023_11_22_int8",
        "zipformer_zh_en_int8": "zipformer_zh_en_2023_11_22_int8",
    }
    return aliases.get(name, name)
