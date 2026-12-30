package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/istu-pro-dev/timetable/backend/internal/auth"
	"github.com/istu-pro-dev/timetable/backend/internal/edit"
	"github.com/istu-pro-dev/timetable/backend/internal/mcp"
)

type mcpArgs map[string]json.RawMessage
type mcpFields map[string]map[string]any
type mcpAction func(context.Context, auth.Principal, mcpArgs) (any, error)

type mcpDomainError string

func (e mcpDomainError) Error() string { return string(e) }

const (
	mcpPageMax    = 100
	mcpReplyLimit = 384 << 10
)

func mcpInt(minimum, maximum int64) map[string]any {
	return map[string]any{"type": "integer", "minimum": minimum, "maximum": maximum}
}

func mcpEnum(items ...string) map[string]any {
	return map[string]any{"type": "string", "enum": items}
}

func mcpStr(limit int64) map[string]any { return map[string]any{"type": "string", "maxLength": limit} }

func mcpPage(fields mcpFields) mcpFields {
	if fields == nil {
		fields = mcpFields{}
	}
	fields["offset"] = mcpInt(0, 1<<31-1)
	fields["limit"] = mcpInt(1, mcpPageMax)
	return fields
}

func mcpInteger(a mcpArgs, field string) int64 {
	var n int64
	_ = json.Unmarshal(a[field], &n)
	return n
}

func mcpString(a mcpArgs, field string) string {
	var value string
	_ = json.Unmarshal(a[field], &value)
	return value
}

func mcpTool(name, description string, fields mcpFields, required []string, action mcpAction) mcp.Tool {
	if fields == nil {
		fields = mcpFields{}
	}
	schema := map[string]any{"type": "object", "properties": fields, "additionalProperties": false}
	if len(required) > 0 {
		schema["required"] = required
	}
	raw, _ := json.Marshal(schema)
	readOnly := strings.HasPrefix(name, "get_") || strings.HasPrefix(name, "list_") ||
		name == "compare_versions" || name == "evaluate_moves"
	return mcp.Tool{
		Name: name, Description: description, InputSchema: raw,
		Annotations: &mcp.ToolAnnotations{ReadOnly: readOnly, Idempotent: readOnly, Destructive: name == "reject_draft"},
		Call: func(ctx context.Context, agent mcp.Principal, raw json.RawMessage) (mcp.ToolResult, error) {
			// Identity is reconstructed exclusively from the authenticated agent,
			// never from a tool argument or a caller-supplied route.
			p := auth.Principal{UserID: agent.UserID, Login: agent.Login, Role: auth.RoleAIAgent}
			args, err := mcpParseArgs(raw, fields, required)
			if err != nil {
				return mcpFailure(err.Error()), nil
			}
			value, err := action(ctx, p, args)
			var public mcpDomainError
			if errors.As(err, &public) {
				return mcpFailure(public.Error()), nil
			}
			if err != nil {
				return mcp.ToolResult{}, err
			}
			object, ok := value.(map[string]any)
			if !ok {
				object = map[string]any{"data": value}
			}
			encoded, err := json.Marshal(object)
			if err != nil {
				return mcp.ToolResult{}, err
			}
			if len(encoded) > mcpReplyLimit {
				return mcpFailure("Ответ слишком большой. Запросите меньшую страницу или конкретный объект."), nil
			}
			return mcp.ToolResult{
				Content:           []mcp.Content{{Type: "text", Text: string(encoded)}},
				StructuredContent: object,
			}, nil
		},
	}
}

func mcpFailure(msg string) mcp.ToolResult {
	result := mcp.ToolResult{IsError: true, Content: []mcp.Content{{Type: "text", Text: msg}}}
	// Native domain 4xx responses already redact private failures. Preserve
	// their machine-readable conflict code and evaluation for planning agents,
	// alongside text for older MCP clients.
	var details map[string]any
	decoder := json.NewDecoder(strings.NewReader(msg))
	decoder.UseNumber()
	if decoder.Decode(&details) == nil && details["error"] != nil {
		result.StructuredContent = details
	}
	return result
}

func mcpParseArgs(raw json.RawMessage, fields mcpFields, required []string) (mcpArgs, error) {
	args := mcpArgs{}
	if len(raw) != 0 && (json.Unmarshal(raw, &args) != nil || args == nil) {
		return nil, mcpDomainError("Ожидается объект аргументов.")
	}
	for _, field := range required {
		if _, ok := args[field]; !ok {
			return nil, mcpDomainError("Нужен аргумент " + field + ".")
		}
	}
	for key, value := range args {
		field, ok := fields[key]
		if !ok {
			return nil, mcpDomainError("Неизвестный аргумент " + key + ".")
		}
		value = bytes.TrimSpace(value)
		if len(value) == 0 || bytes.Equal(value, []byte("null")) {
			return nil, mcpDomainError("Недопустимый аргумент " + key + ".")
		}
		valid := false
		switch field["type"] {
		case "integer":
			var n int64
			valid = json.Unmarshal(value, &n) == nil
			if minimum, ok := field["minimum"].(int64); ok {
				valid = valid && n >= minimum
			}
			if maximum, ok := field["maximum"].(int64); ok {
				valid = valid && n <= maximum
			}
		case "string":
			var valueStr string
			valid = json.Unmarshal(value, &valueStr) == nil && valueStr != ""
			if limit, ok := field["maxLength"].(int64); ok {
				valid = valid && int64(len(valueStr)) <= 4*limit
			}
			if allowed, ok := field["enum"].([]string); ok {
				matches := false
				for _, item := range allowed {
					matches = matches || item == valueStr
				}
				valid = valid && matches
			}
		case "array":
			var items []json.RawMessage
			valid = json.Unmarshal(value, &items) == nil && len(items) >= 1 && len(items) <= 16
		case "object":
			valid = value[0] == '{'
		case "boolean":
			valid = bytes.Equal(value, []byte("true")) || bytes.Equal(value, []byte("false"))
		}
		if !valid {
			return nil, mcpDomainError("Недопустимый аргумент " + key + ".")
		}
	}
	return args, nil
}

// Pagination applies to the explicitly selected public list/section only.
// Bounded totals and cursors let a client read the entire domain, incrementally.
func mcpPaged(args mcpArgs, value any) (map[string]any, error) {
	list, ok := value.([]any)
	if !ok {
		if value == nil {
			list = []any{}
		} else {
			return nil, errors.New("timetable list response was not a list")
		}
	}
	offset := int(mcpInteger(args, "offset"))
	limit := int(mcpInteger(args, "limit"))
	if limit == 0 {
		limit = 40
	}
	start := min(offset, len(list))
	end := min(start+limit, len(list))
	out := map[string]any{"items": list[start:end], "offset": start, "total": len(list)}
	if end < len(list) {
		out["next_offset"] = end
	}
	return out, nil
}

type mcpCapture struct {
	header http.Header
	body   bytes.Buffer
	code   int
}

func (w *mcpCapture) Header() http.Header { return w.header }
func (w *mcpCapture) WriteHeader(code int) {
	if w.code == 0 {
		w.code = code
	}
}
func (w *mcpCapture) Write(b []byte) (int, error) {
	if w.code == 0 {
		w.code = http.StatusOK
	}
	if len(b) > (24<<20)-w.body.Len() {
		return 0, errors.New("timetable response exceeds size limit")
	}
	return w.body.Write(b)
}

// Calls only an explicitly bound domain handler, with the verified AI identity.
// Never use a URL/HTTP method from an MCP caller or forward network credentials.
func mcpInvoke(ctx context.Context, p auth.Principal, method string, handler http.HandlerFunc,
	path map[string]string, query url.Values, body mcpArgs,
) (any, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(raw)
	}
	u := url.URL{Scheme: "http", Host: "timetable.invalid", Path: "/internal-tool", RawQuery: query.Encode()}
	r, err := http.NewRequestWithContext(auth.WithPrincipal(ctx, p), method, u.String(), reader)
	if err != nil {
		return nil, err
	}
	r.Header.Set("Content-Type", "application/json")
	for key, value := range path {
		r.SetPathValue(key, value)
	}
	resp := &mcpCapture{header: make(http.Header)}
	handler.ServeHTTP(resp, r)
	if resp.code < 200 || resp.code >= 500 {
		return nil, fmt.Errorf("timetable tool handler failed (%d)", resp.code)
	}
	if resp.code >= 400 {
		if resp.body.Len() < 24<<10 && json.Valid(resp.body.Bytes()) {
			return nil, mcpDomainError(resp.body.String())
		}
		return nil, mcpDomainError(fmt.Sprintf("Действие отклонено расписанием (HTTP %d).", resp.code))
	}
	if resp.body.Len() == 0 {
		return map[string]any{"ok": true}, nil
	}
	var value any
	dec := json.NewDecoder(&resp.body)
	dec.UseNumber()
	if err := dec.Decode(&value); err != nil {
		return nil, err
	}
	return value, nil
}

type mcpRoute struct {
	method      string
	handler     http.HandlerFunc
	path        map[string]string // handler PathValue -> tool argument
	query       []string
	draftTarget bool
	jobTarget   bool
}

func (s *server) mcpRouteAction(route mcpRoute) mcpAction {
	return func(ctx context.Context, p auth.Principal, args mcpArgs) (any, error) {
		body := mcpArgs{}
		for key, value := range args {
			body[key] = value
		}
		path := make(map[string]string, len(route.path))
		for routerKey, toolKey := range route.path {
			delete(body, toolKey)
			if len(args[toolKey]) == 0 {
				continue
			}
			if args[toolKey][0] == '"' {
				path[routerKey] = mcpString(args, toolKey)
			} else {
				path[routerKey] = strconv.FormatInt(mcpInteger(args, toolKey), 10)
			}
		}
		query := url.Values{}
		for _, field := range route.query {
			delete(body, field)
			if len(args[field]) != 0 {
				if args[field][0] == '"' {
					query.Set(field, mcpString(args, field))
				} else {
					query.Set(field, strconv.FormatInt(mcpInteger(args, field), 10))
				}
			}
		}
		if route.draftTarget {
			ctx = edit.WithDraftTarget(ctx, mcpInteger(args, "scenario_id"), mcpInteger(args, "layer_revision"))
			delete(body, "scenario_id")
			delete(body, "layer_revision")
		}
		if route.jobTarget {
			if err := s.mcpOwnJob(ctx, p.UserID, path["id"]); err != nil {
				return nil, err
			}
		}
		if route.method == http.MethodGet {
			body = nil
		}
		return mcpInvoke(ctx, p, route.method, route.handler, path, query, body)
	}
}

func (s *server) mcpOwnJob(ctx context.Context, owner int64, id string) error {
	if !validJobID(id) {
		return mcpDomainError("Ожидается ID запуска из журнала.")
	}
	var allowed bool
	err := s.store.Pool().QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM schedule_jobs j
		JOIN planning_scenarios sc ON sc.id=j.scenario_id WHERE j.id=$1 AND sc.owner_id=$2)`, id, owner).Scan(&allowed)
	if err != nil {
		return err
	}
	if !allowed {
		return mcpDomainError("Изменить можно только запуск собственного сценария агента.")
	}
	return nil
}
