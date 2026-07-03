//go:build sherpa_models_tool

package main

import (
	"archive/tar"
	"compress/bzip2"
	"context"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type modelFile struct {
	Group   string
	Model   string
	Name    string
	URL     string
	Target  string
	Archive bool
}

var files = []modelFile{
	{
		Group:  "vad",
		Name:   "Ten VAD",
		URL:    "https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/ten-vad.onnx",
		Target: "ten-vad.onnx",
	},
	{
		Group:  "vad",
		Name:   "Silero VAD",
		URL:    "https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/silero_vad.onnx",
		Target: "silero_vad.onnx",
	},
	{
		Group: "asr",
		Model: "funasr_nano_int8,sherpa_onnx_funasr_nano_int8_2025_12_30",
		Name:  "FunASR Nano int8 archive",
		URL:   "https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/sherpa-onnx-funasr-nano-int8-2025-12-30.tar.bz2",
		Target: filepath.Join(
			"csukuangfj",
			"sherpa-onnx-funasr-nano-int8-2025-12-30",
		),
		Archive: true,
	},
	{
		Group: "asr",
		Model: "sense_voice",
		Name:  "SenseVoice model",
		URL:   "https://huggingface.co/csukuangfj/sherpa-onnx-sense-voice-zh-en-ja-ko-yue-2024-07-17/resolve/main/model.onnx",
		Target: filepath.Join(
			"csukuangfj",
			"sherpa-onnx-sense-voice-zh-en-ja-ko-yue-2024-07-17",
			"model.onnx",
		),
	},
	{
		Group: "asr",
		Model: "sense_voice,sense_voice_int8",
		Name:  "SenseVoice tokens",
		URL:   "https://huggingface.co/csukuangfj/sherpa-onnx-sense-voice-zh-en-ja-ko-yue-2024-07-17/resolve/main/tokens.txt",
		Target: filepath.Join(
			"csukuangfj",
			"sherpa-onnx-sense-voice-zh-en-ja-ko-yue-2024-07-17",
			"tokens.txt",
		),
	},
	{
		Group: "asr",
		Model: "sense_voice_int8",
		Name:  "SenseVoice int8 model",
		URL:   "https://huggingface.co/csukuangfj/sherpa-onnx-sense-voice-zh-en-ja-ko-yue-2024-07-17/resolve/main/model.int8.onnx",
		Target: filepath.Join(
			"csukuangfj",
			"sherpa-onnx-sense-voice-zh-en-ja-ko-yue-2024-07-17",
			"model.int8.onnx",
		),
	},
	{
		Group: "asr",
		Model: "paraformer_zh,paraformer_zh_full,paraformer_full",
		Name:  "Paraformer zh full model",
		URL:   "https://huggingface.co/csukuangfj/sherpa-onnx-paraformer-zh-2023-03-28/resolve/main/model.onnx",
		Target: filepath.Join(
			"csukuangfj",
			"sherpa-onnx-paraformer-zh-2023-03-28",
			"model.onnx",
		),
	},
	{
		Group: "asr",
		Model: "paraformer_zh,paraformer_zh_full,paraformer_full",
		Name:  "Paraformer zh full tokens",
		URL:   "https://huggingface.co/csukuangfj/sherpa-onnx-paraformer-zh-2023-03-28/resolve/main/tokens.txt",
		Target: filepath.Join(
			"csukuangfj",
			"sherpa-onnx-paraformer-zh-2023-03-28",
			"tokens.txt",
		),
	},
	{
		Group: "asr",
		Model: "paraformer_zh_int8",
		Name:  "Paraformer zh int8 model",
		URL:   "https://huggingface.co/csukuangfj/sherpa-onnx-paraformer-zh-int8-2025-10-07/resolve/main/model.int8.onnx",
		Target: filepath.Join(
			"csukuangfj",
			"sherpa-onnx-paraformer-zh-int8-2025-10-07",
			"model.int8.onnx",
		),
	},
	{
		Group: "asr",
		Model: "paraformer_zh_int8",
		Name:  "Paraformer zh int8 tokens",
		URL:   "https://huggingface.co/csukuangfj/sherpa-onnx-paraformer-zh-int8-2025-10-07/resolve/main/tokens.txt",
		Target: filepath.Join(
			"csukuangfj",
			"sherpa-onnx-paraformer-zh-int8-2025-10-07",
			"tokens.txt",
		),
	},
	{
		Group: "asr",
		Model: "zipformer_zh_en_2023_11_22,zipformer_zh_en_2023_11_22_int8,zipformer_transducer_zh_en_int8,zipformer_transducer_zh_en_2023_11_22_int8",
		Name:  "Zipformer zh-en archive",
		URL:   "https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/sherpa-onnx-zipformer-zh-en-2023-11-22.tar.bz2",
		Target: filepath.Join(
			"k2-fsa",
			"sherpa-onnx-zipformer-zh-en-2023-11-22",
		),
		Archive: true,
	},
	{
		Group: "tts",
		Model: "vits_melo_tts_zh_en,melo_tts_zh_en,tts_vits_melo_zh_en",
		Name:  "VITS Melo zh-en archive",
		URL:   "https://github.com/k2-fsa/sherpa-onnx/releases/download/tts-models/vits-melo-tts-zh_en.tar.bz2",
		Target: filepath.Join(
			"vits-melo-tts-zh_en",
		),
		Archive: true,
	},
	{
		Group: "kws",
		Model: "kws_wenetspeech_3_3m_mobile",
		Name:  "KWS WenetSpeech 3.3M archive",
		URL:   "https://github.com/k2-fsa/sherpa-onnx/releases/download/kws-models/sherpa-onnx-kws-zipformer-wenetspeech-3.3M-2024-01-01-mobile.tar.bz2",
		Target: filepath.Join(
			"sherpa-onnx-kws-zipformer-wenetspeech-3.3M-2024-01-01-mobile",
		),
		Archive: true,
	},
}

func main() {
	modelsDir := flag.String("models_dir", defaultModelsDir(), "directory where model files are written")
	proxy := flag.String("proxy", envOrDefault("MODEL_DOWNLOAD_PROXY", "http://127.0.0.1:10808"), "HTTP proxy URL, or direct to disable")
	only := flag.String("only", "all", "download group: all, asr, vad, tts, or kws")
	model := flag.String("model", "all", "download voice model preset: all, offline_recommended, funasr_nano_int8, sense_voice, sense_voice_int8, paraformer_zh, paraformer_zh_int8, zipformer_zh_en_2023_11_22, zipformer_zh_en_2023_11_22_int8, vits_melo_tts_zh_en, or kws_wenetspeech_3_3m_mobile")
	force := flag.Bool("force", false, "download even when the target file already exists")
	timeout := flag.Duration("timeout", 30*time.Minute, "per-file download timeout")
	flag.Parse()

	client, err := newHTTPClient(*proxy)
	if err != nil {
		fail(err)
	}
	if err := os.MkdirAll(*modelsDir, 0755); err != nil {
		fail(err)
	}

	fmt.Printf("models_dir=%s\n", mustAbs(*modelsDir))
	fmt.Printf("proxy=%s\n", *proxy)
	fmt.Printf("only=%s\n\n", *only)
	fmt.Printf("model=%s\n\n", *model)

	for _, f := range files {
		if !shouldDownload(f, *only, *model) {
			continue
		}
		target := filepath.Join(*modelsDir, f.Target)
		if err := downloadOne(client, f, target, *force, *timeout); err != nil {
			fail(err)
		}
	}

	fmt.Println("\ndone")
}

func downloadOne(client *http.Client, f modelFile, target string, force bool, timeout time.Duration) error {
	if !force && targetReady(target, f.Archive) {
		fmt.Printf("skip  %-18s %s\n", f.Name, target)
		return nil
	}
	parent := filepath.Dir(target)
	if f.Archive {
		parent = target
	}
	if err := os.MkdirAll(parent, 0755); err != nil {
		return err
	}

	tmp := target + ".tmp"
	if f.Archive {
		tmp = filepath.Join(filepath.Dir(target), filepath.Base(f.URL))
	}
	_ = os.Remove(tmp)

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.URL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "rulego-sherpa-model-downloader/1.0")

	fmt.Printf("get   %-18s %s\n", f.Name, f.URL)
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("%s: %w", f.Name, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("%s: unexpected status %s: %s", f.Name, resp.Status, strings.TrimSpace(string(body)))
	}

	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	written, copyErr := io.Copy(out, resp.Body)
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(tmp)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tmp)
		return closeErr
	}
	if written == 0 {
		_ = os.Remove(tmp)
		return fmt.Errorf("%s: downloaded empty file", f.Name)
	}
	if f.Archive {
		if err := extractArchive(tmp, filepath.Dir(target)); err != nil {
			_ = os.Remove(tmp)
			return fmt.Errorf("%s: %w", f.Name, err)
		}
		_ = os.Remove(tmp)
		if !targetReady(target, true) {
			return fmt.Errorf("%s: extracted archive but %s is missing", f.Name, target)
		}
		fmt.Printf("saved %-18s %s\n", f.Name, target)
		return nil
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return err
	}

	fmt.Printf("saved %-18s %s (%s)\n", f.Name, target, humanSize(written))
	return nil
}

func targetReady(target string, archive bool) bool {
	info, err := os.Stat(target)
	if err != nil {
		return false
	}
	if !archive {
		return info.Size() > 0
	}
	if !info.IsDir() {
		return false
	}
	entries, err := os.ReadDir(target)
	return err == nil && len(entries) > 0
}

func extractArchive(archivePath, destDir string) error {
	file, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer file.Close()

	reader := tar.NewReader(bzip2.NewReader(file))
	for {
		header, err := reader.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name := filepath.Clean(header.Name)
		if name == "." || name == string(filepath.Separator) {
			continue
		}
		target := filepath.Join(destDir, name)
		if !strings.HasPrefix(target, destDir+string(filepath.Separator)) && target != destDir {
			return fmt.Errorf("archive entry escapes destination: %s", header.Name)
		}
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0755); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				return err
			}
			out, err := os.Create(target)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, reader); err != nil {
				_ = out.Close()
				return err
			}
			if err := out.Close(); err != nil {
				return err
			}
		}
	}
}

func newHTTPClient(proxyValue string) (*http.Client, error) {
	transport := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   30 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   30 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
		IdleConnTimeout:       90 * time.Second,
	}

	if !strings.EqualFold(strings.TrimSpace(proxyValue), "direct") && strings.TrimSpace(proxyValue) != "" {
		u, err := url.Parse(proxyValue)
		if err != nil {
			return nil, fmt.Errorf("invalid proxy URL %q: %w", proxyValue, err)
		}
		transport.Proxy = http.ProxyURL(u)
	}

	return &http.Client{
		Transport: transport,
		Timeout:   0,
	}, nil
}

func defaultModelsDir() string {
	if v := strings.TrimSpace(os.Getenv("RULEGO_VOICE_MODEL_DIR")); v != "" {
		return v
	}
	if info, err := os.Stat("models"); err == nil && info.IsDir() {
		return "models"
	}
	return "."
}

func shouldDownload(f modelFile, only, model string) bool {
	switch strings.ToLower(strings.TrimSpace(only)) {
	case "", "all":
		return matchesModel(f, model)
	case "asr":
		return f.Group == "asr" && matchesModel(f, model)
	case "vad":
		return f.Group == "vad"
	case "tts":
		return f.Group == "tts" && matchesModel(f, model)
	case "kws":
		return f.Group == "kws" && matchesModel(f, model)
	default:
		fail(fmt.Errorf("invalid -only value %q, want all/asr/vad/tts/kws", only))
		return false
	}
}

func matchesModel(f modelFile, model string) bool {
	if f.Model == "" {
		return true
	}
	normalized := normalizeModel(model)
	switch normalized {
	case "", "all":
		return true
	case "offline_recommended":
		for _, item := range []string{
			"funasr_nano_int8",
			"paraformer_zh",
			"paraformer_zh_int8",
			"sense_voice",
			"sense_voice_int8",
			"zipformer_zh_en_2023_11_22_int8",
		} {
			if modelListContains(f.Model, item) {
				return true
			}
		}
		return false
	default:
		return modelListContains(f.Model, normalized)
	}
}

func modelListContains(list, model string) bool {
	for _, item := range strings.Split(list, ",") {
		if strings.TrimSpace(item) == model {
			return true
		}
	}
	return false
}

func normalizeModel(model string) string {
	model = strings.ToLower(strings.TrimSpace(model))
	model = strings.ReplaceAll(model, "-", "_")
	switch model {
	case "", "all":
		return "all"
	case "offline_recommended", "recommended", "offline":
		return "offline_recommended"
	case "funasr_nano", "funasr_nano_int8", "sherpa_onnx_funasr_nano_int8_2025_12_30", "sherpa_onnx_funasr_nano_int8":
		return "funasr_nano_int8"
	case "default", "sensevoice", "sense_voice":
		return "sense_voice"
	case "sensevoice_int8", "sense_voice_int8", "multilingual_int8":
		return "sense_voice_int8"
	case "paraformer_zh", "paraformer_zh_full", "paraformer_full":
		return "paraformer_zh"
	case "medium", "paraformer", "paraformer_int8", "paraformer_zh_int8":
		return "paraformer_zh_int8"
	case "large", "transducer_full", "transducer_fp32", "zipformer_wenetspeech_large_zh", "zipformer_wenetspeech_large_zh_full", "zipformer_wenetspeech_large_zh_fp32":
		return "zipformer_zh_en_2023_11_22"
	case "command", "transducer", "transducer_large", "zipformer_transducer", "zipformer_transducer_int8", "zipformer_wenetspeech", "zipformer_wenetspeech_large", "zipformer_wenetspeech_large_zh_int8":
		return "zipformer_zh_en_2023_11_22_int8"
	case "zipformer_zh_en", "zipformer_zh_en_2023_11_22", "zipformer_transducer_zh_en", "zipformer_transducer_zh_en_2023_11_22":
		return "zipformer_zh_en_2023_11_22"
	case "zipformer_zh_en_int8", "zipformer_zh_en_2023_11_22_int8", "zipformer_transducer_zh_en_int8", "zipformer_transducer_zh_en_2023_11_22_int8":
		return "zipformer_zh_en_2023_11_22_int8"
	case "melo", "melo_tts", "melo_tts_zh_en", "vits_melo", "vits_melo_tts_zh_en", "tts_vits_melo_zh_en":
		return "vits_melo_tts_zh_en"
	case "kws", "wakeword", "wake_word", "kws_wenetspeech_3_3m_mobile":
		return "kws_wenetspeech_3_3m_mobile"
	default:
		fail(fmt.Errorf("invalid -model value %q", model))
		return ""
	}
}

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func mustAbs(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	return abs
}

func humanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for value := n / unit; value >= unit; value /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}
