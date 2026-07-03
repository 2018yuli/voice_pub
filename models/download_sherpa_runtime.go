//go:build sherpa_runtime_tool

package main

import (
	"archive/zip"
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

type runtimePackage struct {
	Platform string
	Module   string
	Suffixes []string
}

var runtimePackages = []runtimePackage{
	{
		Platform: "windows",
		Module:   "github.com/k2-fsa/sherpa-onnx-go-windows",
		Suffixes: []string{".dll"},
	},
	{
		Platform: "linux",
		Module:   "github.com/k2-fsa/sherpa-onnx-go-linux",
		Suffixes: []string{".so"},
	},
}

func main() {
	modelsDir := flag.String("models_dir", defaultRuntimeModelsDir(), "directory where runtime libraries are written")
	proxy := flag.String("proxy", envOrDefaultRuntime("MODEL_DOWNLOAD_PROXY", "http://127.0.0.1:10808"), "HTTP proxy URL, or direct to disable")
	goproxy := flag.String("goproxy", envOrDefaultRuntime("RUNTIME_GOPROXY", "https://proxy.golang.org"), "Go module proxy URL")
	version := flag.String("version", "v1.13.3", "sherpa-onnx-go platform module version")
	platform := flag.String("platform", "all", "runtime platform: all, windows, or linux")
	force := flag.Bool("force", false, "overwrite existing runtime libraries")
	timeout := flag.Duration("timeout", 30*time.Minute, "per-package download timeout")
	flag.Parse()

	client, err := newRuntimeHTTPClient(*proxy)
	if err != nil {
		failRuntime(err)
	}

	targetRoot := filepath.Join(*modelsDir, "runtime")
	if err := os.MkdirAll(targetRoot, 0755); err != nil {
		failRuntime(err)
	}

	fmt.Printf("models_dir=%s\n", mustAbsRuntime(*modelsDir))
	fmt.Printf("runtime_dir=%s\n", mustAbsRuntime(targetRoot))
	fmt.Printf("proxy=%s\n", *proxy)
	fmt.Printf("goproxy=%s\n", normalizeGoProxy(*goproxy))
	fmt.Printf("version=%s\n", *version)
	fmt.Printf("platform=%s\n\n", *platform)

	for _, pkg := range runtimePackages {
		if !wantRuntimePlatform(pkg.Platform, *platform) {
			continue
		}
		if err := downloadAndExtractRuntime(client, pkg, *version, normalizeGoProxy(*goproxy), targetRoot, *force, *timeout); err != nil {
			failRuntime(err)
		}
	}

	fmt.Println("\nruntime libraries ready")
	fmt.Println("Windows PATH example:")
	fmt.Printf("  PATH=%s;%%PATH%%\n", filepath.Join(mustAbsRuntime(targetRoot), "windows", "x86_64-pc-windows-gnu"))
	fmt.Println("Linux LD_LIBRARY_PATH example:")
	fmt.Printf("  LD_LIBRARY_PATH=%s:$LD_LIBRARY_PATH\n", filepath.ToSlash(filepath.Join(mustAbsRuntime(targetRoot), "linux", "x86_64-unknown-linux-gnu")))
}

func downloadAndExtractRuntime(client *http.Client, pkg runtimePackage, version, goproxy, targetRoot string, force bool, timeout time.Duration) error {
	zipURL := fmt.Sprintf("%s/%s/@v/%s.zip", strings.TrimRight(goproxy, "/"), pkg.Module, version)
	tmp, err := os.CreateTemp("", strings.ReplaceAll(pkg.Platform, "/", "_")+"-sherpa-runtime-*.zip")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(tmpPath)

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, zipURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "rulego-sherpa-runtime-downloader/1.0")

	fmt.Printf("get   %-7s %s\n", pkg.Platform, zipURL)
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("%s runtime download failed: %w", pkg.Platform, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("%s runtime unexpected status %s: %s", pkg.Platform, resp.Status, strings.TrimSpace(string(body)))
	}

	out, err := os.Create(tmpPath)
	if err != nil {
		return err
	}
	written, copyErr := io.Copy(out, resp.Body)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if written == 0 {
		return fmt.Errorf("%s runtime downloaded empty module zip", pkg.Platform)
	}

	reader, err := zip.OpenReader(tmpPath)
	if err != nil {
		return err
	}
	defer reader.Close()

	extracted := 0
	for _, entry := range reader.File {
		if entry.FileInfo().IsDir() || !runtimeLibrary(entry.Name, pkg.Suffixes) {
			continue
		}
		rel, ok := runtimeLibRelPath(entry.Name)
		if !ok {
			continue
		}
		target := filepath.Join(targetRoot, pkg.Platform, filepath.FromSlash(rel))
		if err := extractZipEntry(entry, target, force); err != nil {
			return err
		}
		extracted++
	}
	if extracted == 0 {
		return fmt.Errorf("%s runtime zip contained no matching libraries", pkg.Platform)
	}
	fmt.Printf("done  %-7s extracted %d libraries\n", pkg.Platform, extracted)
	return nil
}

func extractZipEntry(entry *zip.File, target string, force bool) error {
	if !force {
		if info, err := os.Stat(target); err == nil && info.Size() > 0 {
			fmt.Printf("skip          %s (%s)\n", target, humanSizeRuntime(info.Size()))
			return nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		return err
	}

	source, err := entry.Open()
	if err != nil {
		return err
	}
	defer source.Close()

	tmp := target + ".tmp"
	_ = os.Remove(tmp)
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	written, copyErr := io.Copy(out, source)
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(tmp)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tmp)
		return closeErr
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	fmt.Printf("save          %s (%s)\n", target, humanSizeRuntime(written))
	return nil
}

func runtimeLibrary(name string, suffixes []string) bool {
	lower := strings.ToLower(name)
	if !strings.Contains(lower, "/lib/") {
		return false
	}
	for _, suffix := range suffixes {
		if strings.HasSuffix(lower, suffix) {
			return true
		}
	}
	return false
}

func runtimeLibRelPath(name string) (string, bool) {
	idx := strings.Index(name, "/lib/")
	if idx < 0 {
		return "", false
	}
	rel := name[idx+len("/lib/"):]
	if rel == "" || strings.Contains(rel, "..") {
		return "", false
	}
	return rel, true
}

func newRuntimeHTTPClient(proxyValue string) (*http.Client, error) {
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

	return &http.Client{Transport: transport}, nil
}

func defaultRuntimeModelsDir() string {
	if v := strings.TrimSpace(os.Getenv("RULEGO_VOICE_MODEL_DIR")); v != "" {
		return v
	}
	if info, err := os.Stat("models"); err == nil && info.IsDir() {
		return "models"
	}
	return "."
}

func normalizeGoProxy(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "https://proxy.golang.org"
	}
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == '|' }) {
		part = strings.TrimSpace(part)
		if part != "" && !strings.EqualFold(part, "direct") && !strings.EqualFold(part, "off") {
			return part
		}
	}
	return "https://proxy.golang.org"
}

func wantRuntimePlatform(candidate, selected string) bool {
	switch strings.ToLower(strings.TrimSpace(selected)) {
	case "", "all":
		return true
	case "windows", "win":
		return candidate == "windows"
	case "linux":
		return candidate == "linux"
	default:
		failRuntime(fmt.Errorf("invalid -platform value %q, want all/windows/linux", selected))
		return false
	}
}

func envOrDefaultRuntime(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func mustAbsRuntime(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	return abs
}

func humanSizeRuntime(n int64) string {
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

func failRuntime(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}
