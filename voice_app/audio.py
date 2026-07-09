import base64
import io
import math
import wave
from typing import Tuple

import numpy as np

from .errors import APIError


def decode_pcm_base64(raw: str) -> bytes:
    raw = (raw or "").strip()
    if not raw:
        raise APIError(400, "audioBase64 is required")
    if "," in raw:
        raw = raw.split(",", 1)[1]
    try:
        audio = base64.b64decode(raw, validate=True)
    except ValueError:
        raise APIError(400, "invalid audioBase64")
    if not audio or len(audio) % 2:
        raise APIError(400, "pcm16 audio is empty or malformed")
    return audio


def normalized_sample_rate(sample_rate: int) -> int:
    return sample_rate or 16000


def require_16k(sample_rate: int) -> None:
    if normalized_sample_rate(sample_rate) != 16000:
        raise APIError(400, "sampleRate must be 16000 for this minimal app")


def pcm16_to_float32(pcm: bytes) -> np.ndarray:
    return np.frombuffer(pcm, dtype=np.int16).astype(np.float32) / 32768.0


def float32_to_pcm16(samples: np.ndarray) -> bytes:
    if samples is None or len(samples) == 0:
        return b""
    clipped = np.clip(samples, -1.0, 1.0)
    return (clipped * 32767.0).astype(np.int16).tobytes()


def encode_pcm16_wav(pcm: bytes, sample_rate: int, channels: int = 1, sample_width: int = 2) -> bytes:
    if not pcm:
        raise ValueError("tts audio is empty")
    if sample_width != 2:
        raise ValueError(f"unsupported tts sample width: {sample_width}")
    out = io.BytesIO()
    with wave.open(out, "wb") as wav:
        wav.setnchannels(channels or 1)
        wav.setsampwidth(sample_width)
        wav.setframerate(sample_rate or 24000)
        wav.writeframes(pcm)
    return out.getvalue()


def boost_pcm16_audio(pcm: bytes, target_peak: float = 30000, max_gain: float = 2.4) -> bytes:
    if not pcm:
        return pcm
    samples = np.frombuffer(pcm, dtype=np.int16).astype(np.float64)
    peak = float(np.max(np.abs(samples))) if len(samples) else 0.0
    if peak <= 0:
        return pcm
    gain = min(target_peak / peak, max_gain)
    if gain <= 1:
        return pcm
    boosted = np.round(samples * gain)
    boosted = np.clip(boosted, -32768, 32767).astype(np.int16)
    return boosted.tobytes()


def pcm_duration(byte_len: int, sample_rate: int) -> float:
    if byte_len <= 0 or sample_rate <= 0:
        return 0.0
    return (byte_len / 2) / sample_rate


def sample_info_from_pcm(pcm: bytes, sample_rate: int) -> Tuple[int, int, int]:
    return sample_rate, 1, 2
