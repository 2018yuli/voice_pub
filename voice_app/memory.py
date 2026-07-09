import hashlib
import re
import threading
from dataclasses import dataclass
from datetime import datetime, timedelta, timezone
from pathlib import Path
from typing import List, Optional, Tuple

from .audio import pcm_duration


def now_utc() -> datetime:
    return datetime.now(timezone.utc)


def iso(value: datetime) -> str:
    return value.isoformat().replace("+00:00", "Z")


@dataclass
class AudioChunk:
    start_at: datetime
    end_at: datetime
    sample_rate: int
    bytes_count: int
    pcm: bytes
    source: str = ""


@dataclass
class TranscriptItem:
    start_at: datetime
    end_at: datetime
    text: str
    source: str = ""

    def to_json(self) -> dict:
        return {
            "startAt": iso(self.start_at),
            "endAt": iso(self.end_at),
            "text": self.text,
            "source": self.source,
        }


@dataclass
class WakeHit:
    detected: bool
    keyword: str
    window_sec: int
    detected_at: datetime
    source: str = ""

    def to_json(self) -> dict:
        return {
            "detected": self.detected,
            "keyword": self.keyword,
            "windowSec": self.window_sec,
            "detectedAt": iso(self.detected_at),
            "source": self.source,
        }


class RecentVoiceStore:
    def __init__(self, max_seconds: int) -> None:
        self._max_duration = timedelta(seconds=max(max_seconds, 30))
        self._audio: List[AudioChunk] = []
        self._transcripts: List[TranscriptItem] = []
        self._wake_hits: List[WakeHit] = []
        self._lock = threading.RLock()

    def add_transcript(self, sample_rate: int, pcm: bytes, text: str, source: str) -> None:
        if not pcm or sample_rate <= 0:
            return
        end_at = now_utc()
        start_at = end_at - timedelta(seconds=pcm_duration(len(pcm), sample_rate))
        with self._lock:
            self._audio.append(AudioChunk(start_at, end_at, sample_rate, len(pcm), bytes(pcm), source.strip()))
            text = (text or "").strip()
            if text:
                self._transcripts.append(TranscriptItem(start_at, end_at, text, source.strip()))
            self._prune(end_at)

    def add_wake_hit(self, keyword: str, window_sec: int, source: str) -> None:
        with self._lock:
            self._wake_hits.append(WakeHit(True, (keyword or "").strip(), window_sec, now_utc(), source.strip()))
            self._prune(now_utc())

    def recent_audio(self, seconds: int) -> Tuple[bytes, int, Optional[datetime], Optional[datetime]]:
        seconds = seconds or 15
        cutoff = now_utc() - timedelta(seconds=seconds)
        with self._lock:
            self._prune(now_utc())
            chunks = [item for item in self._audio if item.end_at >= cutoff]
            if not chunks:
                return b"", 0, None, None
            sample_rate = next((item.sample_rate for item in reversed(chunks) if item.sample_rate > 0), 16000)
            merged = b"".join(item.pcm for item in chunks)
            max_bytes = sample_rate * 2 * seconds
            if len(merged) > max_bytes:
                merged = merged[-max_bytes:]
            end_at = max(item.end_at for item in chunks)
            start_at = end_at - timedelta(seconds=pcm_duration(len(merged), sample_rate))
            return merged, sample_rate, start_at, end_at

    def recent_transcripts(self, seconds: int) -> List[dict]:
        seconds = seconds or 15
        cutoff = now_utc() - timedelta(seconds=seconds)
        with self._lock:
            self._prune(now_utc())
            return [item.to_json() for item in self._transcripts if item.end_at >= cutoff]

    def recent_wake_hits(self, seconds: int) -> List[dict]:
        seconds = seconds or 300
        cutoff = now_utc() - timedelta(seconds=seconds)
        with self._lock:
            self._prune(now_utc())
            return [item.to_json() for item in self._wake_hits if item.detected_at >= cutoff]

    def clear(self) -> None:
        with self._lock:
            self._audio = []
            self._transcripts = []
            self._wake_hits = []

    def _prune(self, current: datetime) -> None:
        cutoff = current - self._max_duration
        self._audio = [item for item in self._audio if item.end_at >= cutoff]
        self._transcripts = [item for item in self._transcripts if item.end_at >= cutoff]
        self._wake_hits = [item for item in self._wake_hits if item.detected_at >= cutoff]


class RuntimeUIState:
    def __init__(self) -> None:
        self._capture_active = False
        self._updated_at: Optional[datetime] = None
        self._lock = threading.RLock()

    def set_capture_active(self, active: bool) -> None:
        with self._lock:
            self._capture_active = bool(active)
            self._updated_at = now_utc()

    def snapshot(self) -> Tuple[bool, Optional[datetime]]:
        with self._lock:
            return self._capture_active, self._updated_at


def tts_cache_dir(data_dir: Path) -> Path:
    return data_dir / "tts-cache"


def normalize_audio_id(text: str) -> str:
    digest = hashlib.sha1((text or "").strip().encode("utf-8")).hexdigest()
    return "tts-" + digest


def is_safe_audio_id(value: str) -> bool:
    return bool(value and len(value) <= 128 and re.fullmatch(r"[A-Za-z0-9_-]+", value))
