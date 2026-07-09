import os
import platform
from dataclasses import dataclass
from pathlib import Path
from typing import Iterable, Optional


@dataclass(frozen=True)
class AppConfig:
    addr: str
    models_dir: Path
    data_dir: Path
    asr_model: str
    kws_model: str
    public_base_url: str
    memory_seconds: int
    tts_model_name: str
    tts_model_type: str
    vad_model_type: str
    asr_provider: str
    kws_provider: str
    tts_provider: str
    vad_provider: str
    provider: str
    num_threads: int
    asr_command: str
    kws_command: str
    tts_command: str
    vad_command: str

    @property
    def host(self) -> str:
        value = self.addr.strip()
        if value.startswith(":"):
            return "127.0.0.1"
        if ":" in value:
            return value.rsplit(":", 1)[0] or "127.0.0.1"
        return "127.0.0.1"

    @property
    def port(self) -> int:
        value = self.addr.strip()
        if value.startswith(":"):
            return int(value[1:])
        if ":" in value:
            return int(value.rsplit(":", 1)[1])
        return int(value or "18080")


def load_config() -> AppConfig:
    root = Path.cwd()
    models_dir = first_existing_dir(
        os.environ.get("VOICE_MODELS_DIR", ""),
        str(root / "models"),
    ) or root / "models"
    data_dir = Path(os.environ.get("VOICE_DATA_DIR") or root / "data")
    provider = env("VOICE_PROVIDER", "sherpa")

    return AppConfig(
        addr=env("VOICE_ADDR", ":18080"),
        models_dir=Path(models_dir).resolve(),
        data_dir=data_dir.resolve(),
        asr_model=env("VOICE_ASR_MODEL", "funasr_nano_int8"),
        kws_model=env("VOICE_KWS_MODEL", "kws_wenetspeech_3_3m_mobile"),
        public_base_url=env("VOICE_PUBLIC_BASE_URL", "").rstrip("/"),
        memory_seconds=max(env_int("VOICE_MEMORY_SECONDS", 300), 30),
        tts_model_name=env("VOICE_TTS_MODEL_NAME", "vits_melo_tts_zh_en"),
        tts_model_type=env("VOICE_TTS_MODEL_TYPE", "vits"),
        vad_model_type=env("VOICE_VAD_MODEL_TYPE", "ten"),
        asr_provider=env("ASR_PROVIDER", provider),
        kws_provider=env("KWS_PROVIDER", provider),
        tts_provider=env("TTS_PROVIDER", provider),
        vad_provider=env("VAD_PROVIDER", provider),
        provider=env("SHERPA_ONNX_PROVIDER", "cpu"),
        num_threads=env_int("VOICE_NUM_THREADS", 2),
        asr_command=env("RULEGO_VOICE_ASR_COMMAND", ""),
        kws_command=env("RULEGO_VOICE_KWS_COMMAND", ""),
        tts_command=env("RULEGO_VOICE_TTS_COMMAND", ""),
        vad_command=env("RULEGO_VOICE_VAD_COMMAND", ""),
    )


def prepare_runtime_libraries(cfg: AppConfig) -> None:
    if platform.system().lower() == "windows":
        runtime_dir = cfg.models_dir / "runtime" / "windows" / "x86_64-pc-windows-gnu"
        if runtime_dir.is_dir():
            current = os.environ.get("PATH", "")
            runtime = str(runtime_dir)
            if runtime.lower() not in current.lower():
                os.environ["PATH"] = runtime + os.pathsep + current
        return

    runtime_dir = cfg.models_dir / "runtime" / "linux" / "x86_64-unknown-linux-gnu"
    if runtime_dir.is_dir():
        current = os.environ.get("LD_LIBRARY_PATH", "")
        runtime = str(runtime_dir)
        if runtime not in current.split(os.pathsep):
            os.environ["LD_LIBRARY_PATH"] = runtime + (os.pathsep + current if current else "")


def env(key: str, fallback: str) -> str:
    value = os.environ.get(key, "").strip()
    return value or fallback


def env_int(key: str, fallback: int) -> int:
    try:
        return int(os.environ.get(key, "").strip() or fallback)
    except ValueError:
        return fallback


def has_any_env(keys: Iterable[str]) -> bool:
    return any(os.environ.get(key, "").strip() for key in keys)


def first_existing_dir(*values: str) -> Optional[Path]:
    for value in values:
        if not value:
            continue
        path = Path(value)
        if path.is_dir():
            return path
    return None
