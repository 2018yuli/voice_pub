package main

import (
	"context"
	"embed"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	voiceasr "github.com/rulego/rulego-components-voice/pkg/modules/speech/asr"
	voicekws "github.com/rulego/rulego-components-voice/pkg/modules/speech/kws"
	voicetts "github.com/rulego/rulego-components-voice/pkg/modules/speech/tts"
	voicevad "github.com/rulego/rulego-components-voice/pkg/modules/speech/vad"
	voiceparams "github.com/rulego/rulego-components-voice/pkg/params"
)

//go:embed web/*
var webFS embed.FS

type config struct {
	addr          string
	modelsDir     string
	dataDir       string
	asrModel      string
	kwsModel      string
	publicBaseURL string
	memorySeconds int
	ttsModelName  string
	ttsModelType  string
	vadModelType  string
}

type componentState struct {
	enabled bool
	ready   bool
	err     string
}

type statusResponse struct {
	Status  string `json:"status"`
	Ready   bool   `json:"ready"`
	Enabled bool   `json:"enabled"`
	Error   string `json:"error,omitempty"`
}

type asrRequest struct {
	AudioBase64      string   `json:"audioBase64"`
	MimeType         string   `json:"mimeType"`
	SampleRate       int      `json:"sampleRate"`
	InputDeviceLabel string   `json:"inputDeviceLabel"`
	Hotwords         []string `json:"hotwords"`
}

type asrResponse struct {
	Text     string `json:"text"`
	MimeType string `json:"mimeType,omitempty"`
}

type kwsRequest struct {
	AudioBase64      string `json:"audioBase64"`
	MimeType         string `json:"mimeType"`
	SampleRate       int    `json:"sampleRate"`
	InputDeviceLabel string `json:"inputDeviceLabel"`
}

type kwsResponse struct {
	Detected bool   `json:"detected"`
	Keyword  string `json:"keyword,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
}

type ttsRequest struct {
	Text string `json:"text"`
}

type vadRequest struct {
	AudioBase64      string `json:"audioBase64"`
	MimeType         string `json:"mimeType"`
	SampleRate       int    `json:"sampleRate"`
	InputDeviceLabel string `json:"inputDeviceLabel"`
}

type vadResponse struct {
	IsSpeech  bool    `json:"isSpeech"`
	StartTime float64 `json:"startTime,omitempty"`
	EndTime   float64 `json:"endTime,omitempty"`
	SpeechID  int64   `json:"speechId,omitempty"`
	IsFinal   bool    `json:"isFinal,omitempty"`
	MimeType  string  `json:"mimeType,omitempty"`
}

type uiStateRequest struct {
	CaptureActive bool `json:"captureActive"`
}

type uiStateResponse struct {
	CaptureActive    bool             `json:"captureActive"`
	CaptureUpdatedAt time.Time        `json:"captureUpdatedAt,omitempty"`
	LatestTranscript string           `json:"latestTranscript,omitempty"`
	Transcripts      []transcriptItem `json:"transcripts"`
	LastWake         *wakeHit         `json:"lastWake,omitempty"`
}

type app struct {
	cfg config

	asrMu     sync.Mutex
	asrClient voiceasr.Client
	asrState  componentState

	kwsMu     sync.Mutex
	kwsClient voicekws.Client
	kwsState  componentState

	ttsMu     sync.Mutex
	ttsClient voicetts.Client
	ttsState  componentState

	vadMu     sync.Mutex
	vadClient voicevad.Client
	vadState  componentState

	recent     *recentVoiceStore
	uiState    *runtimeUIState
	mcpHandler http.Handler
}

const defaultWakewordsText = "x iǎo zh ù sh ǒu @小助手\ng uī z é zh ù sh ǒu @规则助手\n"

func main() {
	cfg := loadConfig()
	prepareRuntimeLibraries(cfg)

	application := newApp(cfg)
	defer application.Close()

	server := &http.Server{
		Addr:              cfg.addr,
		Handler:           application.routes(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("voice app listening on http://127.0.0.1%s", cfg.addr)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()

	stopCh := make(chan os.Signal, 1)
	signal.Notify(stopCh, syscall.SIGINT, syscall.SIGTERM)
	<-stopCh

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = server.Shutdown(ctx)
}

func loadConfig() config {
	wd, _ := os.Getwd()
	defaultModelsDir := firstExistingDir(
		os.Getenv("VOICE_MODELS_DIR"),
		filepath.Join(wd, "models"),
	)
	if defaultModelsDir == "" {
		defaultModelsDir = filepath.Join(wd, "models")
	}

	dataDir := strings.TrimSpace(os.Getenv("VOICE_DATA_DIR"))
	if dataDir == "" {
		dataDir = filepath.Join(wd, "data")
	}

	return config{
		addr:          firstNonEmpty(os.Getenv("VOICE_ADDR"), ":18080"),
		modelsDir:     filepath.Clean(defaultModelsDir),
		dataDir:       filepath.Clean(dataDir),
		asrModel:      firstNonEmpty(os.Getenv("VOICE_ASR_MODEL"), "funasr_nano_int8"),
		kwsModel:      firstNonEmpty(os.Getenv("VOICE_KWS_MODEL"), "kws_wenetspeech_3_3m_mobile"),
		publicBaseURL: strings.TrimRight(strings.TrimSpace(os.Getenv("VOICE_PUBLIC_BASE_URL")), "/"),
		memorySeconds: maxInt(envInt("VOICE_MEMORY_SECONDS", 300), 30),
		ttsModelName:  firstNonEmpty(os.Getenv("VOICE_TTS_MODEL_NAME"), "vits_melo_tts_zh_en"),
		ttsModelType:  firstNonEmpty(os.Getenv("VOICE_TTS_MODEL_TYPE"), "vits"),
		vadModelType:  firstNonEmpty(os.Getenv("VOICE_VAD_MODEL_TYPE"), "ten"),
	}
}

func newApp(cfg config) *app {
	a := &app{
		cfg: cfg,
		asrState: componentState{
			enabled: true,
		},
		kwsState: componentState{
			enabled: true,
		},
		ttsState: componentState{
			enabled: true,
		},
		vadState: componentState{
			enabled: true,
		},
		recent: newRecentVoiceStore(time.Duration(cfg.memorySeconds) * time.Second),
		uiState: newRuntimeUIState(),
	}
	a.mcpHandler = http.NotFoundHandler()

	go a.warmASR()
	go a.warmKWS()
	go a.warmTTS()
	go a.warmVAD()
	return a
}

func (a *app) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/healthz", a.handleHealth)
	mux.HandleFunc("/api/voice/asr/status", a.handleASRStatus)
	mux.HandleFunc("/api/voice/asr", a.handleASR)
	mux.HandleFunc("/api/voice/kws/status", a.handleKWSStatus)
	mux.HandleFunc("/api/voice/kws", a.handleKWS)
	mux.HandleFunc("/api/voice/tts/status", a.handleTTSStatus)
	mux.HandleFunc("/api/voice/tts", a.handleTTS)
	mux.HandleFunc("/api/voice/audio/", a.handleTTSAudio)
	mux.HandleFunc("/api/voice/vad/status", a.handleVADStatus)
	mux.HandleFunc("/api/voice/vad", a.handleVAD)
	mux.HandleFunc("/api/voice/vad/reset", a.handleVADReset)
	mux.HandleFunc("/api/voice/ui/state", a.handleUIState)
	mux.HandleFunc("/api/voice/ui/reset", a.handleUIReset)
	mux.Handle("/mcp", a.mcpHandler)
	mux.Handle("/mcp/", a.mcpHandler)

	staticFS := http.FileServer(http.FS(webFS))
	mux.Handle("/web/", http.StripPrefix("/", staticFS))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		http.ServeFileFS(w, r, webFS, "web/index.html")
	})

	return withLogging(withJSONError(mux))
}

func (a *app) Close() error {
	a.asrMu.Lock()
	if a.asrClient != nil {
		_ = a.asrClient.Release()
		a.asrClient = nil
	}
	a.asrMu.Unlock()

	a.kwsMu.Lock()
	if a.kwsClient != nil {
		_ = a.kwsClient.Release()
		a.kwsClient = nil
	}
	a.kwsMu.Unlock()

	a.ttsMu.Lock()
	if a.ttsClient != nil {
		_ = a.ttsClient.Release()
		a.ttsClient = nil
	}
	a.ttsMu.Unlock()

	a.vadMu.Lock()
	if a.vadClient != nil {
		_ = a.vadClient.Release()
		a.vadClient = nil
	}
	a.vadMu.Unlock()
	return nil
}

func (a *app) warmASR() {
	_, err := a.ensureASRClient()
	a.setASRState(err)
}

func (a *app) warmKWS() {
	_, err := a.ensureKWSClient()
	a.setKWSState(err)
}

func (a *app) warmTTS() {
	_, err := a.ensureTTSClient()
	a.setTTSState(err)
}

func (a *app) warmVAD() {
	_, err := a.ensureVADClient()
	a.setVADState(err)
}

func (a *app) ensureASRClient() (voiceasr.Client, error) {
	a.asrMu.Lock()
	defer a.asrMu.Unlock()
	if a.asrClient != nil {
		return a.asrClient, nil
	}
	client, err := voiceasr.NewClient(a.asrArgs())
	if err != nil {
		return nil, err
	}
	a.asrClient = client
	return client, nil
}

func (a *app) ensureKWSClient() (voicekws.Client, error) {
	a.kwsMu.Lock()
	defer a.kwsMu.Unlock()
	if a.kwsClient != nil {
		return a.kwsClient, nil
	}
	args, err := a.kwsArgs()
	if err != nil {
		return nil, err
	}
	client, err := voicekws.NewClient(args)
	if err != nil {
		return nil, err
	}
	a.kwsClient = client
	return client, nil
}

func (a *app) ensureTTSClient() (voicetts.Client, error) {
	a.ttsMu.Lock()
	defer a.ttsMu.Unlock()
	if a.ttsClient != nil {
		return a.ttsClient, nil
	}
	client, err := voicetts.NewClient(a.ttsArgs())
	if err != nil {
		return nil, err
	}
	a.ttsClient = client
	return client, nil
}

func (a *app) ensureVADClient() (voicevad.Client, error) {
	a.vadMu.Lock()
	defer a.vadMu.Unlock()
	if a.vadClient != nil {
		return a.vadClient, nil
	}
	client, err := voicevad.NewClient(a.vadArgs())
	if err != nil {
		return nil, err
	}
	a.vadClient = client
	return client, nil
}

func (a *app) asrArgs() voiceparams.ASRArgs {
	args := voiceparams.NewASRArgs()
	if !hasAnyEnv("ASR_MODEL_DIR", "ASR_MODEL_PATH") {
		args.ModelDir = a.cfg.modelsDir
	}
	applyASRModelPreset(&args, a.cfg.asrModel)
	args.SampleRate = 16000
	args.Normalize()
	return args
}

func (a *app) kwsArgs() (voiceparams.KWSArgs, error) {
	args := voiceparams.NewKWSArgs()
	if !hasAnyEnv("KWS_MODEL_DIR", "KWS_MODEL_PATH") {
		args.ModelDir = a.cfg.modelsDir
	}
	applyKWSModelPreset(&args, a.cfg.kwsModel)
	if !hasAnyEnv("KWS_KEYWORDS_FILE") {
		path, err := a.ensureWakewordsFile()
		if err != nil {
			return voiceparams.KWSArgs{}, err
		}
		args.KeywordsFile = path
	}
	args.SampleRate = 16000
	args.Normalize()
	return args, nil
}

func (a *app) ttsArgs() voiceparams.TTSArgs {
	args := voiceparams.NewTTSArgs()
	if !hasAnyEnv("TTS_MODEL_DIR", "TTS_MODEL_PATH") {
		args.ModelDir = a.cfg.modelsDir
	}
	if !hasAnyEnv("TTS_MODEL_NAME") {
		args.ModelName = a.cfg.ttsModelName
	}
	if !hasAnyEnv("TTS_MODEL_TYPE") {
		args.ModelType = a.cfg.ttsModelType
	}
	args.Normalize()
	return args
}

func (a *app) vadArgs() voiceparams.VADArgs {
	args := voiceparams.NewVADArgs()
	if !hasAnyEnv("VAD_MODEL_DIR", "VAD_MODEL_PATH") {
		if modelDir := a.defaultVADModelDir(); modelDir != "" {
			args.ModelDir = modelDir
		}
	}
	if !hasAnyEnv("VAD_MODEL_TYPE") {
		args.ModelType = a.cfg.vadModelType
	}
	args.SampleRate = 16000
	args.Normalize()
	return args
}

func (a *app) setASRState(err error) {
	a.asrMu.Lock()
	defer a.asrMu.Unlock()
	a.asrState.ready = err == nil
	a.asrState.err = errorString(err)
}

func (a *app) setKWSState(err error) {
	a.kwsMu.Lock()
	defer a.kwsMu.Unlock()
	a.kwsState.ready = err == nil
	a.kwsState.err = errorString(err)
}

func (a *app) setTTSState(err error) {
	a.ttsMu.Lock()
	defer a.ttsMu.Unlock()
	a.ttsState.ready = err == nil
	a.ttsState.err = errorString(err)
}

func (a *app) setVADState(err error) {
	a.vadMu.Lock()
	defer a.vadMu.Unlock()
	a.vadState.ready = err == nil
	a.vadState.err = errorString(err)
}

func (a *app) asrStatus() statusResponse {
	a.asrMu.Lock()
	defer a.asrMu.Unlock()
	return componentStatus(a.asrState)
}

func (a *app) kwsStatus() statusResponse {
	a.kwsMu.Lock()
	defer a.kwsMu.Unlock()
	return componentStatus(a.kwsState)
}

func (a *app) ttsStatus() statusResponse {
	a.ttsMu.Lock()
	defer a.ttsMu.Unlock()
	return componentStatus(a.ttsState)
}

func (a *app) vadStatus() statusResponse {
	a.vadMu.Lock()
	defer a.vadMu.Unlock()
	return componentStatus(a.vadState)
}

func componentStatus(state componentState) statusResponse {
	resp := statusResponse{
		Enabled: state.enabled,
		Ready:   state.ready,
	}
	switch {
	case !state.enabled:
		resp.Status = "disabled"
	case state.ready:
		resp.Status = "ready"
	case state.err != "":
		resp.Status = "error"
		resp.Error = state.err
	default:
		resp.Status = "initializing"
	}
	return resp
}

func (a *app) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"modelsDir": a.cfg.modelsDir,
		"dataDir":   a.cfg.dataDir,
	})
}

func (a *app) handleASRStatus(w http.ResponseWriter, r *http.Request) {
	requireMethod(r, http.MethodGet)
	writeJSON(w, http.StatusOK, a.asrStatus())
}

func (a *app) handleKWSStatus(w http.ResponseWriter, r *http.Request) {
	requireMethod(r, http.MethodGet)
	writeJSON(w, http.StatusOK, a.kwsStatus())
}

func (a *app) handleTTSStatus(w http.ResponseWriter, r *http.Request) {
	requireMethod(r, http.MethodGet)
	writeJSON(w, http.StatusOK, a.ttsStatus())
}

func (a *app) handleVADStatus(w http.ResponseWriter, r *http.Request) {
	requireMethod(r, http.MethodGet)
	writeJSON(w, http.StatusOK, a.vadStatus())
}

func (a *app) handleASR(w http.ResponseWriter, r *http.Request) {
	requireMethod(r, http.MethodPost)
	var req asrRequest
	decodeJSONBody(r, &req)

	audio := decodePCMBase64(req.AudioBase64)
	if sampleRate := normalizedSampleRate(req.SampleRate); sampleRate != 16000 {
		panic(httpError{StatusCode: http.StatusBadRequest, Message: "sampleRate must be 16000 for this minimal app"})
	}
	client, err := a.ensureASRClient()
	a.setASRState(err)
	if err != nil {
		panic(httpError{StatusCode: http.StatusBadRequest, Message: err.Error()})
	}
	text, err := client.Transcribe(r.Context(), audio)
	a.setASRState(err)
	if err != nil {
		panic(httpError{StatusCode: http.StatusBadRequest, Message: err.Error()})
	}
	a.recent.addTranscript(16000, audio, text, req.InputDeviceLabel)
	writeJSON(w, http.StatusOK, asrResponse{
		Text:     strings.TrimSpace(text),
		MimeType: req.MimeType,
	})
}

func (a *app) handleKWS(w http.ResponseWriter, r *http.Request) {
	requireMethod(r, http.MethodPost)
	var req kwsRequest
	decodeJSONBody(r, &req)

	audio := decodePCMBase64(req.AudioBase64)
	if sampleRate := normalizedSampleRate(req.SampleRate); sampleRate != 16000 {
		panic(httpError{StatusCode: http.StatusBadRequest, Message: "sampleRate must be 16000 for this minimal app"})
	}
	client, err := a.ensureKWSClient()
	a.setKWSState(err)
	if err != nil {
		panic(httpError{StatusCode: http.StatusBadRequest, Message: err.Error()})
	}
	result, err := client.Detect(r.Context(), audio)
	a.setKWSState(err)
	if err != nil {
		panic(httpError{StatusCode: http.StatusBadRequest, Message: err.Error()})
	}
	if result != nil && result.Detected {
		a.recent.addWakeHit(result.Keyword, 0, req.InputDeviceLabel)
	}
	writeJSON(w, http.StatusOK, kwsResponse{
		Detected: result != nil && result.Detected,
		Keyword:  strings.TrimSpace(result.Keyword),
		MimeType: req.MimeType,
	})
}

func (a *app) handleTTS(w http.ResponseWriter, r *http.Request) {
	requireMethod(r, http.MethodPost)
	var req ttsRequest
	decodeJSONBody(r, &req)
	text := strings.TrimSpace(req.Text)
	if text == "" {
		panic(httpError{StatusCode: http.StatusBadRequest, Message: "text is required"})
	}

	wav, _, _, err := a.synthesizeAndCache(r.Context(), text)
	if err != nil {
		panic(httpError{StatusCode: http.StatusBadRequest, Message: err.Error()})
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(wav)
}

func (a *app) handleTTSAudio(w http.ResponseWriter, r *http.Request) {
	requireMethod(r, http.MethodGet)
	audioID := strings.TrimPrefix(r.URL.Path, "/api/voice/audio/")
	audioID = strings.TrimSpace(audioID)
	data, err := a.readTTSAudio(audioID)
	if err != nil {
		panic(httpError{StatusCode: http.StatusNotFound, Message: err.Error()})
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func (a *app) handleVAD(w http.ResponseWriter, r *http.Request) {
	requireMethod(r, http.MethodPost)
	var req vadRequest
	decodeJSONBody(r, &req)

	audio := decodePCMBase64(req.AudioBase64)
	if sampleRate := normalizedSampleRate(req.SampleRate); sampleRate != 16000 {
		panic(httpError{StatusCode: http.StatusBadRequest, Message: "sampleRate must be 16000 for this minimal app"})
	}
	client, err := a.ensureVADClient()
	a.setVADState(err)
	if err != nil {
		panic(httpError{StatusCode: http.StatusBadRequest, Message: err.Error()})
	}
	result, err := client.Detect(r.Context(), audio)
	a.setVADState(err)
	if err != nil {
		panic(httpError{StatusCode: http.StatusBadRequest, Message: err.Error()})
	}
	if result == nil {
		result = &voicevad.Result{}
	}
	writeJSON(w, http.StatusOK, vadResponse{
		IsSpeech:  result.IsSpeech,
		StartTime: result.StartTime,
		EndTime:   result.EndTime,
		SpeechID:  result.SpeechID,
		IsFinal:   result.IsFinal,
		MimeType:  req.MimeType,
	})
}

func (a *app) handleVADReset(w http.ResponseWriter, r *http.Request) {
	requireMethod(r, http.MethodPost)
	client, err := a.ensureVADClient()
	a.setVADState(err)
	if err != nil {
		panic(httpError{StatusCode: http.StatusBadRequest, Message: err.Error()})
	}
	err = client.Reset()
	a.setVADState(err)
	if err != nil {
		panic(httpError{StatusCode: http.StatusBadRequest, Message: err.Error()})
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *app) handleUIState(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, a.currentUIState())
	case http.MethodPost:
		var req uiStateRequest
		decodeJSONBody(r, &req)
		a.uiState.setCaptureActive(req.CaptureActive)
		writeJSON(w, http.StatusOK, a.currentUIState())
	default:
		panic(httpError{StatusCode: http.StatusMethodNotAllowed, Message: "method not allowed"})
	}
}

func (a *app) handleUIReset(w http.ResponseWriter, r *http.Request) {
	requireMethod(r, http.MethodPost)
	a.recent.clear()
	writeJSON(w, http.StatusOK, a.currentUIState())
}

func (a *app) currentUIState() uiStateResponse {
	transcripts := a.recent.recentTranscripts(a.cfg.memorySeconds)
	latestFirst := make([]transcriptItem, 0, minInt(len(transcripts), 6))
	for i := len(transcripts) - 1; i >= 0 && len(latestFirst) < 6; i-- {
		latestFirst = append(latestFirst, transcripts[i])
	}

	var latestText string
	if len(latestFirst) > 0 {
		latestText = latestFirst[0].Text
	}

	var lastWake *wakeHit
	wakeHits := a.recent.recentWakeHits(a.cfg.memorySeconds)
	if len(wakeHits) > 0 {
		item := wakeHits[len(wakeHits)-1]
		lastWake = &item
	}

	captureActive, updatedAt := a.uiState.snapshot()
	return uiStateResponse{
		CaptureActive:    captureActive,
		CaptureUpdatedAt: updatedAt,
		LatestTranscript: latestText,
		Transcripts:      latestFirst,
		LastWake:         lastWake,
	}
}

func (a *app) synthesizeAndCache(ctx context.Context, text string) ([]byte, string, string, error) {
	client, err := a.ensureTTSClient()
	a.setTTSState(err)
	if err != nil {
		return nil, "", "", err
	}
	audio, err := client.Synthesize(ctx, text)
	a.setTTSState(err)
	if err != nil {
		return nil, "", "", err
	}
	sampleRate, channels, sampleWidth := client.GetSampleInfo()
	audio = boostPCM16Audio(audio, sampleWidth, 30000, 2.4)
	wav, err := encodePCM16WAV(audio, sampleRate, channels, sampleWidth)
	if err != nil {
		return nil, "", "", err
	}
	audioID, audioPath, err := a.cacheTTSAudio(text, wav)
	if err != nil {
		return nil, "", "", err
	}
	return wav, audioID, audioPath, nil
}

func (a *app) audioURL(audioID string) string {
	path := "/api/voice/audio/" + audioID
	if a.cfg.publicBaseURL == "" {
		return path
	}
	return a.cfg.publicBaseURL + path
}

func (a *app) defaultVADModelDir() string {
	candidates := []string{
		filepath.Join(a.cfg.modelsDir, "vad"),
		a.cfg.modelsDir,
	}
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return candidate
		}
	}
	return a.cfg.modelsDir
}

func applyASRModelPreset(args *voiceparams.ASRArgs, modelName string) {
	if args == nil {
		return
	}
	switch normalizeASRModelName(modelName) {
	case "funasr_nano_int8":
		args.ModelType = "funasr_nano"
		base := filepath.Join(args.ModelDir, "csukuangfj", "sherpa-onnx-funasr-nano-int8-2025-12-30")
		args.EmbeddingPath = filepath.Join(base, "embedding.int8.onnx")
		args.AdaptorPath = filepath.Join(base, "encoder_adaptor.int8.onnx")
		args.LLMPath = filepath.Join(base, "llm.int8.onnx")
		args.TokenizerPath = filepath.Join(base, "Qwen3-0.6B")
		args.TokensPath = ""
	case "", "sense_voice":
		args.ModelType = "sense_voice"
		base := filepath.Join(args.ModelDir, "csukuangfj", "sherpa-onnx-sense-voice-zh-en-ja-ko-yue-2024-07-17")
		args.ModelPath = filepath.Join(base, "model.onnx")
		args.TokensPath = filepath.Join(base, "tokens.txt")
	case "sense_voice_int8":
		args.ModelType = "sense_voice"
		base := filepath.Join(args.ModelDir, "csukuangfj", "sherpa-onnx-sense-voice-zh-en-ja-ko-yue-2024-07-17")
		args.ModelPath = filepath.Join(base, "model.int8.onnx")
		args.TokensPath = filepath.Join(base, "tokens.txt")
	case "paraformer_zh_int8":
		args.ModelType = "paraformer"
		base := filepath.Join(args.ModelDir, "csukuangfj", "sherpa-onnx-paraformer-zh-int8-2025-10-07")
		args.ModelPath = filepath.Join(base, "model.int8.onnx")
		args.TokensPath = filepath.Join(base, "tokens.txt")
	case "zipformer_zh_en_2023_11_22_int8":
		args.ModelType = "transducer"
		base := filepath.Join(args.ModelDir, "k2-fsa", "sherpa-onnx-zipformer-zh-en-2023-11-22")
		args.EncoderPath = filepath.Join(base, "encoder-epoch-34-avg-19.int8.onnx")
		args.DecoderPath = filepath.Join(base, "decoder-epoch-34-avg-19.onnx")
		args.JoinerPath = filepath.Join(base, "joiner-epoch-34-avg-19.int8.onnx")
		args.TokensPath = filepath.Join(base, "tokens.txt")
	}
}

func applyKWSModelPreset(args *voiceparams.KWSArgs, modelName string) {
	if args == nil {
		return
	}
	switch normalizeKWSModelName(modelName) {
	case "", "kws_wenetspeech_3_3m_mobile":
		args.Provider = "sherpa"
		args.ModelType = "transducer"
		base := filepath.Join(args.ModelDir, "sherpa-onnx-kws-zipformer-wenetspeech-3.3M-2024-01-01-mobile")
		args.EncoderPath = filepath.Join(base, "encoder-epoch-12-avg-2-chunk-16-left-64.int8.onnx")
		args.DecoderPath = filepath.Join(base, "decoder-epoch-12-avg-2-chunk-16-left-64.onnx")
		args.JoinerPath = filepath.Join(base, "joiner-epoch-12-avg-2-chunk-16-left-64.int8.onnx")
		args.TokensPath = filepath.Join(base, "tokens.txt")
	}
}

func normalizeASRModelName(modelName string) string {
	modelName = strings.ToLower(strings.TrimSpace(modelName))
	modelName = strings.ReplaceAll(modelName, "-", "_")
	switch modelName {
	case "", "default", "funasr_nano", "funasr_nano_int8":
		return "funasr_nano_int8"
	case "sensevoice", "sense_voice":
		return "sense_voice"
	case "sensevoice_int8", "sense_voice_int8":
		return "sense_voice_int8"
	case "paraformer", "paraformer_zh", "paraformer_zh_int8":
		return "paraformer_zh_int8"
	case "zipformer", "zipformer_zh_en_int8", "zipformer_zh_en_2023_11_22_int8":
		return "zipformer_zh_en_2023_11_22_int8"
	default:
		return modelName
	}
}

func normalizeKWSModelName(modelName string) string {
	modelName = strings.ToLower(strings.TrimSpace(modelName))
	modelName = strings.ReplaceAll(modelName, "-", "_")
	switch modelName {
	case "", "default", "kws", "wakeword", "wake_word":
		return "kws_wenetspeech_3_3m_mobile"
	default:
		return modelName
	}
}

func (a *app) ensureWakewordsFile() (string, error) {
	path := filepath.Join(a.cfg.dataDir, "voice-wakewords.txt")
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return "", fmt.Errorf("create wakewords directory: %w", err)
	}
	if _, err := os.Stat(path); err == nil {
		return path, nil
	} else if !os.IsNotExist(err) {
		return "", fmt.Errorf("stat wakewords file: %w", err)
	}
	if err := os.WriteFile(path, []byte(defaultWakewordsText), 0644); err != nil {
		return "", fmt.Errorf("write wakewords file: %w", err)
	}
	return path, nil
}

func prepareRuntimeLibraries(cfg config) {
	if runtime.GOOS != "windows" {
		return
	}
	archDir := "x86_64-pc-windows-gnu"
	if runtime.GOARCH == "386" {
		archDir = "i686-pc-windows-gnu"
	}
	runtimeDir := filepath.Join(cfg.modelsDir, "runtime", "windows", archDir)
	info, err := os.Stat(runtimeDir)
	if err != nil || !info.IsDir() {
		return
	}
	pathValue := os.Getenv("PATH")
	if !strings.Contains(strings.ToLower(pathValue), strings.ToLower(runtimeDir)) {
		_ = os.Setenv("PATH", runtimeDir+";"+pathValue)
	}
}

type httpError struct {
	StatusCode int
	Message    string
}

func (e httpError) Error() string {
	return e.Message
}

func withLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(start).Round(time.Millisecond))
	})
}

func withJSONError(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				switch err := recovered.(type) {
				case httpError:
					writeJSON(w, err.StatusCode, map[string]string{"error": err.Message})
				case error:
					writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				default:
					writeJSON(w, http.StatusInternalServerError, map[string]string{"error": fmt.Sprint(recovered)})
				}
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func requireMethod(r *http.Request, method string) {
	if r.Method != method {
		panic(httpError{StatusCode: http.StatusMethodNotAllowed, Message: "method not allowed"})
	}
}

func decodeJSONBody(r *http.Request, dst any) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 32<<20))
	if err != nil {
		panic(httpError{StatusCode: http.StatusBadRequest, Message: "read request body failed"})
	}
	if err := json.Unmarshal(body, dst); err != nil {
		panic(httpError{StatusCode: http.StatusBadRequest, Message: "invalid json body"})
	}
}

func decodePCMBase64(raw string) []byte {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		panic(httpError{StatusCode: http.StatusBadRequest, Message: "audioBase64 is required"})
	}
	if i := strings.Index(raw, ","); i >= 0 {
		raw = raw[i+1:]
	}
	audio, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		panic(httpError{StatusCode: http.StatusBadRequest, Message: "invalid audioBase64"})
	}
	if len(audio) == 0 || len(audio)%2 != 0 {
		panic(httpError{StatusCode: http.StatusBadRequest, Message: "pcm16 audio is empty or malformed"})
	}
	return audio
}

func normalizedSampleRate(sampleRate int) int {
	if sampleRate <= 0 {
		return 16000
	}
	return sampleRate
}

func encodePCM16WAV(audio []byte, sampleRate, channels, sampleWidth int) ([]byte, error) {
	if len(audio) == 0 {
		return nil, fmt.Errorf("tts audio is empty")
	}
	if sampleRate <= 0 {
		sampleRate = 24000
	}
	if channels <= 0 {
		channels = 1
	}
	if sampleWidth <= 0 {
		sampleWidth = 2
	}
	if sampleWidth != 2 {
		return nil, fmt.Errorf("unsupported tts sample width: %d", sampleWidth)
	}
	dataSize := len(audio)
	blockAlign := channels * sampleWidth
	byteRate := sampleRate * blockAlign
	out := make([]byte, 44+dataSize)
	copy(out[0:4], []byte("RIFF"))
	binary.LittleEndian.PutUint32(out[4:8], uint32(36+dataSize))
	copy(out[8:12], []byte("WAVE"))
	copy(out[12:16], []byte("fmt "))
	binary.LittleEndian.PutUint32(out[16:20], 16)
	binary.LittleEndian.PutUint16(out[20:22], 1)
	binary.LittleEndian.PutUint16(out[22:24], uint16(channels))
	binary.LittleEndian.PutUint32(out[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(out[28:32], uint32(byteRate))
	binary.LittleEndian.PutUint16(out[32:34], uint16(blockAlign))
	binary.LittleEndian.PutUint16(out[34:36], uint16(sampleWidth*8))
	copy(out[36:40], []byte("data"))
	binary.LittleEndian.PutUint32(out[40:44], uint32(dataSize))
	copy(out[44:], audio)
	return out, nil
}

func boostPCM16Audio(audio []byte, sampleWidth int, targetPeak, maxGain float64) []byte {
	out := make([]byte, len(audio))
	copy(out, audio)
	if len(out) == 0 || sampleWidth != 2 {
		return out
	}
	maxAbs := 0.0
	for i := 0; i+1 < len(out); i += 2 {
		sample := float64(int16(binary.LittleEndian.Uint16(out[i : i+2])))
		if abs := math.Abs(sample); abs > maxAbs {
			maxAbs = abs
		}
	}
	if maxAbs <= 0 {
		return out
	}
	gain := targetPeak / maxAbs
	if gain > maxGain {
		gain = maxGain
	}
	if gain <= 1 {
		return out
	}
	for i := 0; i+1 < len(out); i += 2 {
		sample := float64(int16(binary.LittleEndian.Uint16(out[i : i+2])))
		amplified := int(math.Round(sample * gain))
		if amplified > math.MaxInt16 {
			amplified = math.MaxInt16
		}
		if amplified < math.MinInt16 {
			amplified = math.MinInt16
		}
		binary.LittleEndian.PutUint16(out[i:i+2], uint16(int16(amplified)))
	}
	return out
}

func writeJSON(w http.ResponseWriter, statusCode int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(payload)
}

func hasAnyEnv(keys ...string) bool {
	for _, key := range keys {
		if strings.TrimSpace(os.Getenv(key)) != "" {
			return true
		}
	}
	return false
}

func envInt(key string, fallback int) int {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	var parsed int
	if _, err := fmt.Sscanf(value, "%d", &parsed); err != nil {
		return fallback
	}
	return parsed
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func firstExistingDir(values ...string) string {
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		info, err := os.Stat(value)
		if err == nil && info.IsDir() {
			return value
		}
	}
	return ""
}

func errorString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
