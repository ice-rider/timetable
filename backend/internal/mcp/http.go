package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Supported MCP protocol revisions are negotiated at initialization; only the March 2025 revision allows batching.
const (
	Protocol20250326 = "2025-03-26"
	Protocol20250618 = "2025-06-18"
	Protocol20251125 = "2025-11-25"

	latestProtocol = Protocol20251125
	maxBody        = 512 << 10
	maxResult      = 1 << 20 // per message, including the JSON-RPC envelope
	maxBatch       = 8       // only for protocol 2025-03-26
	maxTools       = 128
	maxRequestTime = 20 * time.Second
	maxConcurrent  = 8
	toolBurst      = 16
	toolRate       = 2 // process-wide calls per second (bursts allowed)
)

// ErrUnavailable may be returned by an authenticator when the verification
// service is unavailable. The response never includes the original error.
var ErrUnavailable = errors.New("MCP verification unavailable")

// Principal is an authenticated MCP-only account; its credentials are not
// passed to tools. Account lookup and authorization are the caller's job.
type Principal struct {
	UserID int64
	Login  string
}

// Content is MCP text content. The timetable server does not serve files,
// images or arbitrary remote resources through MCP.
type Content struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// ToolResult carries a tool's content and distinguishes tool-reported failures from protocol errors.
type ToolResult struct {
	Content           []Content `json:"content"`
	StructuredContent any       `json:"structuredContent,omitempty"`
	IsError           bool      `json:"isError,omitempty"`
}

// TextResult wraps text as the sole content item in a successful tool result.
func TextResult(text string) ToolResult {
	return ToolResult{Content: []Content{{Type: "text", Text: text}}}
}

// Tool describes a registry entry. The callback validates tool-specific
// argument types, restrictions, and authorization. A plain error is converted
// to sanitized execution failure. Deliberate user-facing errors can instead
// return a redacted ToolResult with IsError set.
type Tool struct {
	Name        string
	Description string
	InputSchema json.RawMessage
	Annotations *ToolAnnotations
	Call        func(context.Context, Principal, json.RawMessage) (ToolResult, error)
}

// ToolAnnotations inform local client approval UI; they are not enforcement.
type ToolAnnotations struct {
	ReadOnly    bool `json:"readOnlyHint"`
	Destructive bool `json:"destructiveHint"`
	Idempotent  bool `json:"idempotentHint"`
	OpenWorld   bool `json:"openWorldHint"`
}

// Config supplies authentication, the tool registry, allowed origins, and the server identity.
type Config struct {
	Authenticate   func(context.Context, string) (Principal, error)
	Tools          []Tool
	AllowedOrigins []string
	Name           string
	Version        string
}

type toolDefinition struct {
	Name        string           `json:"name"`
	Description string           `json:"description,omitempty"`
	InputSchema json.RawMessage  `json:"inputSchema"`
	Annotations *ToolAnnotations `json:"annotations,omitempty"`
}

type implementation struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type handler struct {
	authenticate func(context.Context, string) (Principal, error)
	toolCalls    map[string]Tool
	tools        []toolDefinition
	origins      map[string]struct{}
	info         implementation
	slots        chan struct{}
	rate         callBucket
}

var toolName = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)

// NewHandler implements JSON responses over stateless MCP Streamable HTTP.
// Mount at the same path for GET and POST: authenticated GET returns 405 as no
// SSE stream is offered. Native clients usually omit the Origin header; any
// supplied Origin must exactly match a configured HTTP(S) origin.
func NewHandler(config Config) (http.Handler, error) {
	if config.Authenticate == nil {
		return nil, errors.New("MCP requires bearer authentication")
	}
	if len(config.Tools) > maxTools {
		return nil, errors.New("too many MCP tools")
	}
	if config.Name == "" {
		config.Name = "timetable"
	}
	if config.Version == "" {
		config.Version = "0.2"
	}
	h := &handler{
		authenticate: config.Authenticate,
		toolCalls:    make(map[string]Tool, len(config.Tools)),
		tools:        make([]toolDefinition, 0, len(config.Tools)),
		origins:      make(map[string]struct{}, len(config.AllowedOrigins)),
		info:         implementation{Name: config.Name, Version: config.Version},
		slots:        make(chan struct{}, maxConcurrent),
		rate:         callBucket{tokens: toolBurst},
	}
	for _, origin := range config.AllowedOrigins {
		u, err := url.Parse(origin)
		if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" ||
			u.ForceQuery || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" ||
			(u.Scheme != "https" && u.Scheme != "http") || u.String() != origin {
			return nil, errors.New("invalid MCP allowed origin: use an exact HTTP(S) origin without path")
		}
		h.origins[origin] = struct{}{}
	}
	for _, tool := range config.Tools {
		var schema map[string]json.RawMessage
		var schemaType string
		if !toolName.MatchString(tool.Name) || tool.Call == nil || len(tool.Description) > 4096 ||
			len(tool.InputSchema) > 16<<10 || json.Unmarshal(tool.InputSchema, &schema) != nil ||
			json.Unmarshal(schema["type"], &schemaType) != nil || schemaType != "object" {
			return nil, fmt.Errorf("invalid MCP tool definition %q", tool.Name)
		}
		if _, exists := h.toolCalls[tool.Name]; exists {
			return nil, fmt.Errorf("duplicate MCP tool %q", tool.Name)
		}
		h.toolCalls[tool.Name] = tool
		h.tools = append(h.tools, toolDefinition{
			Name: tool.Name, Description: tool.Description, InputSchema: bytes.Clone(tool.InputSchema), Annotations: tool.Annotations,
		})
	}
	slices.SortFunc(h.tools, func(a, b toolDefinition) int { return strings.Compare(a.Name, b.Name) })
	if body, err := json.Marshal(h.tools); err != nil || len(body) > maxResult/2 {
		return nil, errors.New("MCP tool catalogue exceeds response limit")
	}
	return h, nil
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Add("Vary", "Origin, Accept, MCP-Protocol-Version")
	if !h.allowedOrigin(r.Header.Values("Origin")) {
		http.Error(w, "Forbidden origin", http.StatusForbidden)
		return
	}
	token, ok := readBearer(r.Header.Values("Authorization"))
	if !ok {
		unauthorized(w)
		return
	}
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	default:
		w.Header().Set("Retry-After", "1")
		http.Error(w, "MCP server is busy", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), maxRequestTime)
	defer cancel()
	principal, err := h.authenticate(ctx, token)
	if errors.Is(err, ErrUnavailable) {
		http.Error(w, "MCP authorization service unavailable", http.StatusServiceUnavailable)
		return
	}
	if err != nil || principal.UserID <= 0 {
		unauthorized(w)
		return
	}
	versions := r.Header.Values("MCP-Protocol-Version")
	version := Protocol20250326 // Streamable HTTP backwards-compatible default.
	if len(versions) > 0 {
		if len(versions) != 1 || !supportedProtocol(versions[0]) {
			http.Error(w, "Unsupported MCP-Protocol-Version", http.StatusBadRequest)
			return
		}
		version = versions[0]
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if !acceptsJSON(r.Header.Values("Accept")) {
		http.Error(w, "MCP requires a JSON response", http.StatusNotAcceptable)
		return
	}
	media, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" || (params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8")) {
		http.Error(w, "MCP requires application/json (UTF-8)", http.StatusUnsupportedMediaType)
		return
	}
	// Bound occupied slots even if the request body arrives slowly. The
	// controller may be unsupported on wrappers; the body size limit still applies.
	controller := http.NewResponseController(w)
	if deadline, ok := ctx.Deadline(); ok && controller.SetReadDeadline(deadline) == nil {
		defer func() { _ = controller.SetReadDeadline(time.Time{}) }()
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			http.Error(w, "MCP body exceeds the limit", http.StatusRequestEntityTooLarge)
			return
		}
		writeRPC(w, http.StatusBadRequest, marshalRPC(failure(nil, -32700, "Could not read JSON message")))
		return
	}
	raw = bytes.Trim(raw, " \t\r\n")
	if !utf8.Valid(raw) || !json.Valid(raw) {
		writeRPC(w, http.StatusBadRequest, marshalRPC(failure(nil, -32700, "Invalid JSON")))
		return
	}
	if raw[0] == '[' {
		h.batch(ctx, w, principal, version, raw)
		return
	}
	result, status := h.dispatch(ctx, principal, version, raw, false)
	if result == nil {
		w.WriteHeader(status)
		return
	}
	writeRPC(w, status, marshalRPC(*result))
}

func (h *handler) allowedOrigin(values []string) bool {
	if len(values) == 0 {
		return true
	}
	if len(values) != 1 {
		return false
	}
	_, ok := h.origins[values[0]]
	return ok
}

var bearerToken = regexp.MustCompile(`^[A-Za-z0-9._~+/-]+=*$`)

func readBearer(values []string) (string, bool) {
	if len(values) != 1 || len(values[0]) > 2048 {
		return "", false
	}
	scheme, token, ok := strings.Cut(values[0], " ")
	token = strings.TrimLeft(token, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || !bearerToken.MatchString(token) {
		return "", false
	}
	return token, true
}

func unauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Bearer realm="timetable-mcp"`)
	http.Error(w, "MCP bearer credential required", http.StatusUnauthorized)
}

func supportedProtocol(version string) bool {
	return version == Protocol20250326 || version == Protocol20250618 || version == Protocol20251125
}

func acceptsJSON(headers []string) bool {
	if len(headers) == 0 {
		return true
	}
	mostSpecific, quality := -1, 0.0
	for _, header := range headers {
		for _, raw := range strings.Split(header, ",") {
			media, params, err := mime.ParseMediaType(strings.TrimSpace(raw))
			if err != nil {
				continue
			}
			specificity := -1
			switch media {
			case "application/json":
				specificity = 2
			case "application/*":
				specificity = 1
			case "*/*":
				specificity = 0
			}
			if specificity < mostSpecific || specificity < 0 {
				continue
			}
			q := 1.0
			if raw := params["q"]; raw != "" {
				value, err := strconv.ParseFloat(raw, 64)
				if err != nil || !(value >= 0 && value <= 1) {
					continue
				}
				q = value
			}
			if specificity > mostSpecific || q > quality {
				mostSpecific, quality = specificity, q
			}
		}
	}
	return quality > 0
}

type callBucket struct {
	mu     sync.Mutex
	last   time.Time
	tokens float64
}

func (b *callBucket) take(now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.last.IsZero() {
		b.last = now
	} else if now.After(b.last) {
		b.tokens = min(toolBurst, b.tokens+now.Sub(b.last).Seconds()*toolRate)
		b.last = now
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}
