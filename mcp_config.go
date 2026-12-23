package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"strings"
)

// McpConfigService 管理 MCP 接口开关与访问令牌（保存在 settings 表）。
type McpConfigService struct {
	db       *sql.DB
	envToken string
}

func NewMcpConfigService(db *sql.DB) *McpConfigService {
	return &McpConfigService{
		db:       db,
		envToken: strings.TrimSpace(os.Getenv("MCP_API_KEY")),
	}
}

func (m *McpConfigService) readSetting(key string) (any, bool) {
	var raw string
	err := m.db.QueryRow("SELECT value FROM settings WHERE key = ?", key).Scan(&raw)
	if err != nil {
		return nil, false
	}
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return raw, true
	}
	return v, true
}

func (m *McpConfigService) writeSetting(key string, value any) error {
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = m.db.Exec("INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value", key, string(b))
	return err
}

func (m *McpConfigService) getEnabled() bool {
	v, ok := m.readSetting("mcpEnabled")
	if !ok {
		return true
	}
	if b, ok := v.(bool); ok {
		return b
	}
	return false
}

func (m *McpConfigService) getStoredToken() string {
	v, ok := m.readSetting("mcpToken")
	if !ok {
		return ""
	}
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func (m *McpConfigService) getEffectiveToken() string {
	if m.envToken != "" {
		return m.envToken
	}
	return m.getStoredToken()
}

func generateMcpToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// ensureToken 启动时若无令牌则自动生成并持久化。
func (m *McpConfigService) ensureToken() (string, error) {
	t := m.getEffectiveToken()
	if t != "" {
		return t, nil
	}
	t, err := generateMcpToken()
	if err != nil {
		return "", err
	}
	if err := m.writeSetting("mcpToken", t); err != nil {
		return "", err
	}
	return t, nil
}

func (m *McpConfigService) setEnabled(enabled bool) bool {
	_ = m.writeSetting("mcpEnabled", enabled)
	return m.getEnabled()
}

// regenerateToken 重新生成 MCP 访问令牌（若通过环境变量配置则不允许轮换）。
func (m *McpConfigService) regenerateToken() (string, error) {
	if m.envToken != "" {
		return "", httpErr(http.StatusBadRequest, "已通过环境变量 MCP_API_KEY 配置令牌，不能在页面轮换")
	}
	t, err := generateMcpToken()
	if err != nil {
		return "", err
	}
	if err := m.writeSetting("mcpToken", t); err != nil {
		return "", err
	}
	return t, nil
}

func (m *McpConfigService) adminConfig() map[string]any {
	source := "generated"
	if m.envToken != "" {
		source = "env"
	}
	return map[string]any{
		"enabled":      m.getEnabled(),
		"token":        m.getEffectiveToken(),
		"tokenSource":  source,
		"transport":    "streamable-http",
		"endpointPath": "/mcp",
	}
}

func (m *McpConfigService) tokenMatches(candidate string) bool {
	expected := m.getEffectiveToken()
	if expected == "" || candidate == "" {
		return false
	}
	a := sha256.Sum256([]byte(candidate))
	b := sha256.Sum256([]byte(expected))
	return subtle.ConstantTimeCompare(a[:], b[:]) == 1
}

func (s *Server) mcpConfigPayload() map[string]any {
	out := s.mcp.adminConfig()
	out["serverName"] = "label-editor"
	out["tools"] = mcpToolNames()
	out["endpointUrl"] = s.mcpEndpointURL()
	out["listen"] = defaultMcpListenAddr()
	if s.mcpListenAddr != "" {
		out["listen"] = s.mcpListenAddr
	}
	if s.mcpListenErrMsg != "" {
		out["listenError"] = s.mcpListenErrMsg
	}
	return out
}

func (s *Server) handleMcpConfigGet(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.mcpConfigPayload())
}

func (s *Server) handleMcpConfigUpdate(w http.ResponseWriter, r *http.Request) {
	body, err := readJSONMap(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if v, ok := body["enabled"]; ok {
		enabled := false
		switch t := v.(type) {
		case bool:
			enabled = t
		case float64:
			enabled = t != 0
		case string:
			enabled = t != ""
		case nil:
			enabled = false
		}
		s.mcp.setEnabled(enabled)
	}
	if v, ok := body["regenerateToken"].(bool); ok && v {
		if _, err := s.mcp.regenerateToken(); err != nil {
			writeError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, s.mcpConfigPayload())
}
