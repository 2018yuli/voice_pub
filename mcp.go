//go:build mcp

package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"
)

func (a *app) newMCPHTTPHandler() http.Handler {
	server := mcpserver.NewMCPServer("voice-mcp", "1.0.0")
	a.registerMCPTools(server)
	return mcpserver.NewStreamableHTTPServer(server, mcpserver.WithEndpointPath("/mcp"))
}

func (a *app) registerMCPTools(server *mcpserver.MCPServer) {
	server.AddTool(mcp.Tool{
		Name:        "voice_get_recent_text",
		Description: "Get transcript from the most recent N seconds of captured voice audio. By default it reruns ASR on the recent audio window.",
		InputSchema: mcp.ToolInputSchema{
			Type: "object",
			Properties: map[string]any{
				"seconds": map[string]any{
					"type":        "number",
					"description": "Recent audio window in seconds. Default 15.",
				},
				"mode": map[string]any{
					"type":        "string",
					"description": "rerun or cached. rerun will run ASR again on the recent audio window.",
				},
			},
		},
	}, a.handleMCPRecentText)

	server.AddTool(mcp.Tool{
		Name:        "voice_detect_recent_wake",
		Description: "Run wake-word detection against the most recent N seconds of captured voice audio.",
		InputSchema: mcp.ToolInputSchema{
			Type: "object",
			Properties: map[string]any{
				"seconds": map[string]any{
					"type":        "number",
					"description": "Recent audio window in seconds. Default 10.",
				},
			},
		},
	}, a.handleMCPDetectRecentWake)

	server.AddTool(mcp.Tool{
		Name:        "voice_list_recent_wake_hits",
		Description: "List recorded wake-word hits from the recent N seconds.",
		InputSchema: mcp.ToolInputSchema{
			Type: "object",
			Properties: map[string]any{
				"seconds": map[string]any{
					"type":        "number",
					"description": "Recent wake-hit window in seconds. Default 300.",
				},
			},
		},
	}, a.handleMCPListWakeHits)

	server.AddTool(mcp.Tool{
		Name:        "voice_tts",
		Description: "Synthesize text to wav audio. Returns a cached audio url and optional base64 payload.",
		InputSchema: mcp.ToolInputSchema{
			Type: "object",
			Properties: map[string]any{
				"text": map[string]any{
					"type":        "string",
					"description": "Text to synthesize.",
				},
				"includeAudioBase64": map[string]any{
					"type":        "boolean",
					"description": "Include wav audio as base64 in the response.",
				},
			},
			Required: []string{"text"},
		},
	}, a.handleMCPTTS)
}

func (a *app) handleMCPRecentText(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	args := toolArgs(request)
	seconds := clampInt(numberArg(args, "seconds", 15), 1, 300)
	mode := strings.ToLower(stringArg(args, "mode", "rerun"))

	segments := a.recent.recentTranscripts(seconds)
	cachedText := joinTranscriptText(segments)
	result := map[string]any{
		"seconds":    seconds,
		"mode":       mode,
		"cachedText": cachedText,
		"segments":   segments,
	}

	if mode != "cached" {
		audio, sampleRate, startAt, endAt := a.recent.recentAudio(seconds)
		result["audioAvailable"] = len(audio) > 0
		if len(audio) > 0 {
			client, err := a.ensureASRClient()
			a.setASRState(err)
			if err != nil {
				return mcpErrorResult(err), nil
			}
			text, err := client.Transcribe(ctx, audio)
			a.setASRState(err)
			if err != nil {
				return mcpErrorResult(err), nil
			}
			result["text"] = strings.TrimSpace(text)
			result["audioWindow"] = map[string]any{
				"startAt":    startAt,
				"endAt":      endAt,
				"sampleRate": sampleRate,
				"bytes":      len(audio),
			}
		} else {
			result["text"] = cachedText
		}
	} else {
		result["text"] = cachedText
	}

	return mcpJSONResult(result), nil
}

func (a *app) handleMCPDetectRecentWake(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	args := toolArgs(request)
	seconds := clampInt(numberArg(args, "seconds", 10), 1, 120)
	audio, _, startAt, endAt := a.recent.recentAudio(seconds)
	if len(audio) == 0 {
		return mcpJSONResult(map[string]any{
			"seconds":        seconds,
			"detected":       false,
			"keyword":        "",
			"audioAvailable": false,
		}), nil
	}

	client, err := a.ensureKWSClient()
	a.setKWSState(err)
	if err != nil {
		return mcpErrorResult(err), nil
	}
	result, err := client.Detect(ctx, audio)
	a.setKWSState(err)
	if err != nil {
		return mcpErrorResult(err), nil
	}
	if result != nil && result.Detected {
		a.recent.addWakeHit(result.Keyword, seconds, "mcp-recent-audio")
	}

	return mcpJSONResult(map[string]any{
		"seconds":        seconds,
		"detected":       result != nil && result.Detected,
		"keyword":        strings.TrimSpace(result.Keyword),
		"audioAvailable": true,
		"audioWindow": map[string]any{
			"startAt": startAt,
			"endAt":   endAt,
			"bytes":   len(audio),
		},
		"recentHits": a.recent.recentWakeHits(seconds),
	}), nil
}

func (a *app) handleMCPListWakeHits(_ context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	args := toolArgs(request)
	seconds := clampInt(numberArg(args, "seconds", 300), 1, 3600)
	return mcpJSONResult(map[string]any{
		"seconds": seconds,
		"hits":    a.recent.recentWakeHits(seconds),
	}), nil
}

func (a *app) handleMCPTTS(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	args := toolArgs(request)
	text := strings.TrimSpace(stringArg(args, "text", ""))
	includeAudioBase64 := boolArg(args, "includeAudioBase64", false)
	if text == "" {
		return mcpErrorResult(fmt.Errorf("text is required")), nil
	}

	wav, audioID, audioPath, err := a.synthesizeAndCache(ctx, text)
	if err != nil {
		return mcpErrorResult(err), nil
	}

	result := map[string]any{
		"text":      text,
		"audioId":   audioID,
		"audioUrl":  a.audioURL(audioID),
		"audioPath": audioPath,
		"mimeType":  "audio/wav",
		"bytes":     len(wav),
	}
	if includeAudioBase64 {
		result["audioBase64"] = base64.StdEncoding.EncodeToString(wav)
	}
	return mcpJSONResult(result), nil
}

func toolArgs(request mcp.CallToolRequest) map[string]any {
	if request.Params.Arguments == nil {
		return map[string]any{}
	}
	if args, ok := request.Params.Arguments.(map[string]any); ok {
		return args
	}
	if args, ok := request.Params.Arguments.(map[string]interface{}); ok {
		return args
	}
	return map[string]any{}
}

func numberArg(args map[string]any, key string, fallback int) int {
	value, ok := args[key]
	if !ok || value == nil {
		return fallback
	}
	switch typed := value.(type) {
	case float64:
		return int(typed)
	case float32:
		return int(typed)
	case int:
		return typed
	case int64:
		return int(typed)
	default:
		return fallback
	}
}

func boolArg(args map[string]any, key string, fallback bool) bool {
	value, ok := args[key]
	if !ok || value == nil {
		return fallback
	}
	typed, ok := value.(bool)
	if !ok {
		return fallback
	}
	return typed
}

func stringArg(args map[string]any, key, fallback string) string {
	value, ok := args[key]
	if !ok || value == nil {
		return fallback
	}
	typed, ok := value.(string)
	if !ok {
		return fallback
	}
	return strings.TrimSpace(typed)
}

func clampInt(value, minValue, maxValue int) int {
	if value < minValue {
		return minValue
	}
	if value > maxValue {
		return maxValue
	}
	return value
}

func joinTranscriptText(items []transcriptItem) string {
	parts := make([]string, 0, len(items))
	for _, item := range items {
		text := strings.TrimSpace(item.Text)
		if text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, "\n")
}

func mcpJSONResult(payload any) *mcp.CallToolResult {
	body, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return mcpErrorResult(err)
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{
			mcp.TextContent{Type: "text", Text: string(body)},
		},
	}
}

func mcpErrorResult(err error) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{
			mcp.TextContent{Type: "text", Text: err.Error()},
		},
	}
}
