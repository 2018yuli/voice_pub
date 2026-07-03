package main

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type audioChunk struct {
	StartAt    time.Time `json:"startAt"`
	EndAt      time.Time `json:"endAt"`
	SampleRate int       `json:"sampleRate"`
	Bytes      int       `json:"bytes"`
	PCM        []byte    `json:"-"`
	Source     string    `json:"source,omitempty"`
}

type transcriptItem struct {
	StartAt time.Time `json:"startAt"`
	EndAt   time.Time `json:"endAt"`
	Text    string    `json:"text"`
	Source  string    `json:"source,omitempty"`
}

type wakeHit struct {
	Detected   bool      `json:"detected"`
	Keyword    string    `json:"keyword,omitempty"`
	WindowSec  int       `json:"windowSec"`
	DetectedAt time.Time `json:"detectedAt"`
	Source     string    `json:"source,omitempty"`
}

type recentVoiceStore struct {
	mu          sync.Mutex
	maxDuration time.Duration
	audio       []audioChunk
	transcripts []transcriptItem
	wakeHits    []wakeHit
}

type runtimeUIState struct {
	mu            sync.Mutex
	captureActive bool
	updatedAt     time.Time
}

func newRecentVoiceStore(maxDuration time.Duration) *recentVoiceStore {
	if maxDuration <= 0 {
		maxDuration = 5 * time.Minute
	}
	return &recentVoiceStore{maxDuration: maxDuration}
}

func newRuntimeUIState() *runtimeUIState {
	return &runtimeUIState{}
}

func (s *recentVoiceStore) addTranscript(sampleRate int, pcm []byte, text, source string) {
	if s == nil || len(pcm) == 0 || sampleRate <= 0 {
		return
	}
	now := time.Now()
	duration := pcmDuration(len(pcm), sampleRate)
	start := now.Add(-duration)
	chunk := audioChunk{
		StartAt:    start,
		EndAt:      now,
		SampleRate: sampleRate,
		Bytes:      len(pcm),
		PCM:        cloneBytes(pcm),
		Source:     strings.TrimSpace(source),
	}

	item := transcriptItem{
		StartAt: start,
		EndAt:   now,
		Text:    strings.TrimSpace(text),
		Source:  strings.TrimSpace(source),
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.audio = append(s.audio, chunk)
	if item.Text != "" {
		s.transcripts = append(s.transcripts, item)
	}
	s.pruneLocked(now)
}

func (s *recentVoiceStore) addWakeHit(keyword string, windowSec int, source string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.wakeHits = append(s.wakeHits, wakeHit{
		Detected:   true,
		Keyword:    strings.TrimSpace(keyword),
		WindowSec:  windowSec,
		DetectedAt: time.Now(),
		Source:     strings.TrimSpace(source),
	})
	s.pruneLocked(time.Now())
}

func (s *recentVoiceStore) recentAudio(seconds int) ([]byte, int, time.Time, time.Time) {
	if s == nil {
		return nil, 0, time.Time{}, time.Time{}
	}
	if seconds <= 0 {
		seconds = 15
	}
	cutoff := time.Now().Add(-time.Duration(seconds) * time.Second)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(time.Now())

	var merged []byte
	sampleRate := 16000
	var endAt time.Time
	for _, item := range s.audio {
		if item.EndAt.Before(cutoff) {
			continue
		}
		if item.SampleRate > 0 {
			sampleRate = item.SampleRate
		}
		merged = append(merged, item.PCM...)
		if item.EndAt.After(endAt) {
			endAt = item.EndAt
		}
	}
	if len(merged) == 0 {
		return nil, 0, time.Time{}, time.Time{}
	}

	maxBytes := sampleRate * 2 * seconds
	if maxBytes > 0 && len(merged) > maxBytes {
		merged = cloneBytes(merged[len(merged)-maxBytes:])
	} else {
		merged = cloneBytes(merged)
	}
	startAt := endAt.Add(-pcmDuration(len(merged), sampleRate))
	return merged, sampleRate, startAt, endAt
}

func (s *recentVoiceStore) recentTranscripts(seconds int) []transcriptItem {
	if s == nil {
		return nil
	}
	if seconds <= 0 {
		seconds = 15
	}
	cutoff := time.Now().Add(-time.Duration(seconds) * time.Second)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(time.Now())

	out := make([]transcriptItem, 0, len(s.transcripts))
	for _, item := range s.transcripts {
		if item.EndAt.Before(cutoff) {
			continue
		}
		out = append(out, item)
	}
	return out
}

func (s *recentVoiceStore) recentWakeHits(seconds int) []wakeHit {
	if s == nil {
		return nil
	}
	if seconds <= 0 {
		seconds = 300
	}
	cutoff := time.Now().Add(-time.Duration(seconds) * time.Second)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(time.Now())

	out := make([]wakeHit, 0, len(s.wakeHits))
	for _, item := range s.wakeHits {
		if item.DetectedAt.Before(cutoff) {
			continue
		}
		out = append(out, item)
	}
	return out
}

func (s *recentVoiceStore) pruneLocked(now time.Time) {
	cutoff := now.Add(-s.maxDuration)

	filterAudio := s.audio[:0]
	for _, item := range s.audio {
		if item.EndAt.Before(cutoff) {
			continue
		}
		filterAudio = append(filterAudio, item)
	}
	s.audio = filterAudio

	filterTranscript := s.transcripts[:0]
	for _, item := range s.transcripts {
		if item.EndAt.Before(cutoff) {
			continue
		}
		filterTranscript = append(filterTranscript, item)
	}
	s.transcripts = filterTranscript

	filterWake := s.wakeHits[:0]
	for _, item := range s.wakeHits {
		if item.DetectedAt.Before(cutoff) {
			continue
		}
		filterWake = append(filterWake, item)
	}
	s.wakeHits = filterWake
}

func (s *recentVoiceStore) clear() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.audio = nil
	s.transcripts = nil
	s.wakeHits = nil
}

func (s *runtimeUIState) setCaptureActive(active bool) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.captureActive = active
	s.updatedAt = time.Now()
}

func (s *runtimeUIState) snapshot() (bool, time.Time) {
	if s == nil {
		return false, time.Time{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.captureActive, s.updatedAt
}

func pcmDuration(byteLen, sampleRate int) time.Duration {
	if byteLen <= 0 || sampleRate <= 0 {
		return 0
	}
	samples := byteLen / 2
	return time.Duration(float64(samples) / float64(sampleRate) * float64(time.Second))
}

func cloneBytes(src []byte) []byte {
	if len(src) == 0 {
		return nil
	}
	dst := make([]byte, len(src))
	copy(dst, src)
	return dst
}

func (a *app) cacheTTSAudio(text string, wav []byte) (string, string, error) {
	if len(wav) == 0 {
		return "", "", fmt.Errorf("tts audio is empty")
	}
	audioID := normalizeAudioID(text)
	path := filepath.Join(a.ttsCacheDir(), audioID+".wav")
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return "", "", err
	}
	if err := os.WriteFile(path, wav, 0644); err != nil {
		return "", "", err
	}
	return audioID, path, nil
}

func (a *app) readTTSAudio(audioID string) ([]byte, error) {
	if !isSafeAudioID(audioID) {
		return nil, fmt.Errorf("invalid audio id")
	}
	path := filepath.Join(a.ttsCacheDir(), audioID+".wav")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("audio is empty")
	}
	return data, nil
}

func (a *app) ttsCacheDir() string {
	return filepath.Join(a.cfg.dataDir, "tts-cache")
}

func normalizeAudioID(text string) string {
	sum := sha1.Sum([]byte(strings.TrimSpace(text)))
	return "tts-" + hex.EncodeToString(sum[:])
}

func isSafeAudioID(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > 128 {
		return false
	}
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
		case r == '-' || r == '_':
		default:
			return false
		}
	}
	return true
}
