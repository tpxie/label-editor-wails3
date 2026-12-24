package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"strings"
)

type mcpRPCErrorObj struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type mcpRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *mcpRPCErrorObj `json:"error,omitempty"`
}

type mcpRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type mcpToolResult struct {
	Content []map[string]any
}

var mcpBearerRe = regexp.MustCompile(`(?i)^Bearer\s+(.+)$`)

func getMcpBearerToken(r *http.Request) string {
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	m := mcpBearerRe.FindStringSubmatch(header)
	if m == nil {
		return ""
	}
	return strings.TrimSpace(m[1])
}

func mcpRPCErrorResponse(w http.ResponseWriter, status, code int, message string) {
	writeJSON(w, status, mcpRPCResponse{
		JSONRPC: "2.0",
		ID:      json.RawMessage("null"),
		Error:   &mcpRPCErrorObj{Code: code, Message: message},
	})
}

func (s *Server) handleMcpRequest(w http.ResponseWriter, r *http.Request) {
	if !s.mcp.getEnabled() {
		mcpRPCErrorResponse(w, http.StatusForbidden, -32000, "MCP 接口已在「打印设置」中关闭")
		return
	}
	token := getMcpBearerToken(r)
	if token == "" || !s.mcp.tokenMatches(token) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="label-editor-mcp"`)
		mcpRPCErrorResponse(w, http.StatusUnauthorized, -32001, "未授权：请在请求头携带 Authorization: Bearer <MCP 访问令牌>")
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		mcpRPCErrorResponse(w, http.StatusMethodNotAllowed, -32000, "MCP 无状态接口仅支持 POST（Streamable HTTP）")
		return
	}

	const maxBody = 40 * 1024 * 1024
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil {
		mcpRPCErrorResponse(w, http.StatusBadRequest, -32700, "读取请求内容失败")
		return
	}
	if len(body) > maxBody {
		mcpRPCErrorResponse(w, http.StatusRequestEntityTooLarge, -32600, "请求内容过大")
		return
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		mcpRPCErrorResponse(w, http.StatusBadRequest, -32700, "Parse error")
		return
	}

	if trimmed[0] == '[' {
		var rawList []json.RawMessage
		if err := json.Unmarshal(trimmed, &rawList); err != nil {
			mcpRPCErrorResponse(w, http.StatusBadRequest, -32700, "Parse error")
			return
		}
		responses := make([]mcpRPCResponse, 0, len(rawList))
		for _, raw := range rawList {
			if resp, ok := s.processMcpRawRequest(raw); ok {
				responses = append(responses, resp)
			}
		}
		if len(responses) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		writeJSON(w, http.StatusOK, responses)
		return
	}

	resp, ok := s.processMcpRawRequest(trimmed)
	if !ok {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	if resp.Error != nil && resp.Error.Code == -32700 {
		writeJSON(w, http.StatusBadRequest, resp)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) processMcpRawRequest(raw json.RawMessage) (mcpRPCResponse, bool) {
	var req mcpRPCRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return mcpRPCResponse{
			JSONRPC: "2.0",
			ID:      json.RawMessage("null"),
			Error:   &mcpRPCErrorObj{Code: -32700, Message: "Parse error"},
		}, true
	}
	id := req.ID
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	isNotification := len(req.ID) == 0 || strings.HasPrefix(req.Method, "notifications/")
	if isNotification {
		return mcpRPCResponse{}, false
	}
	if req.JSONRPC != "2.0" || req.Method == "" {
		return mcpRPCResponse{
			JSONRPC: "2.0",
			ID:      id,
			Error:   &mcpRPCErrorObj{Code: -32600, Message: "Invalid Request"},
		}, true
	}

	result, rpcErr := s.dispatchMcpRequest(req.Method, req.Params)
	if rpcErr != nil {
		return mcpRPCResponse{JSONRPC: "2.0", ID: id, Error: rpcErr}, true
	}
	return mcpRPCResponse{JSONRPC: "2.0", ID: id, Result: result}, true
}

func (s *Server) dispatchMcpRequest(method string, params json.RawMessage) (any, *mcpRPCErrorObj) {
	switch method {
	case "initialize":
		protocol := "2025-03-26"
		if len(params) > 0 {
			var p struct {
				ProtocolVersion string `json:"protocolVersion"`
			}
			if err := json.Unmarshal(params, &p); err == nil && strings.TrimSpace(p.ProtocolVersion) != "" {
				protocol = strings.TrimSpace(p.ProtocolVersion)
			}
		}
		return map[string]any{
			"protocolVersion": protocol,
			"capabilities": map[string]any{
				"tools": map[string]any{},
			},
			"serverInfo": map[string]any{
				"name":    "label-editor",
				"version": "1.0.4",
			},
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		tools := s.mcpTools()
		out := make([]map[string]any, 0, len(tools))
		for _, t := range tools {
			item := map[string]any{
				"name":        t.Name,
				"description": t.Description,
				"inputSchema": t.InputSchema,
			}
			if t.Title != "" {
				item["title"] = t.Title
			}
			out = append(out, item)
		}
		return map[string]any{"tools": out}, nil
	case "tools/call":
		var p struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if len(params) > 0 {
			if err := json.Unmarshal(params, &p); err != nil {
				return nil, &mcpRPCErrorObj{Code: -32602, Message: "Invalid params"}
			}
		}
		if p.Arguments == nil {
			p.Arguments = map[string]any{}
		}
		tool := s.mcpFindTool(p.Name)
		if tool == nil {
			return nil, &mcpRPCErrorObj{Code: -32602, Message: fmt.Sprintf("Tool %s not found", p.Name)}
		}
		res, err := tool.Handler(p.Arguments)
		if err != nil {
			msg := err.Error()
			log.Printf("[mcp] 工具 %s 失败: %s", p.Name, msg)
			return map[string]any{
				"isError": true,
				"content": []any{map[string]any{"type": "text", "text": "错误：" + msg}},
			}, nil
		}
		return mcpResultToCallResult(res), nil
	default:
		return nil, &mcpRPCErrorObj{Code: -32601, Message: "Method not found"}
	}
}

func prettyJSONString(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return fmt.Sprintf("%v", v)
	}
	return strings.TrimRight(buf.String(), "\n")
}

func mcpResultToCallResult(res any) map[string]any {
	switch v := res.(type) {
	case mcpToolResult:
		content := make([]any, 0, len(v.Content))
		for _, c := range v.Content {
			content = append(content, c)
		}
		return map[string]any{"content": content}
	case string:
		return map[string]any{"content": []any{map[string]any{"type": "text", "text": v}}}
	default:
		return map[string]any{"content": []any{map[string]any{"type": "text", "text": prettyJSONString(v)}}}
	}
}

func (s *Server) mcpHTTPServer(addr string) *http.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", s.handleMcpRequest)
	return &http.Server{Addr: addr, Handler: mux}
}
