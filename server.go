package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

type Server struct {
	cfg             *Config
	db              *sql.DB
	settings        *SettingsService
	queue           *PrintQueue
	mcp             *McpConfigService
	mcpHTTP         *http.Server
	mcpListenAddr   string
	mcpListenErrMsg string
}

func NewServer(cfg *Config) (*Server, error) {
	db, err := openDB(cfg.DBPath)
	if err != nil {
		return nil, fmt.Errorf("打开数据库失败：%w", err)
	}
	settings := NewSettingsService(db)
	mcpCfg := NewMcpConfigService(db)
	if _, err := mcpCfg.ensureToken(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("初始化 MCP 访问令牌失败：%w", err)
	}
	s := &Server{
		cfg:      cfg,
		db:       db,
		settings: settings,
		queue:    NewPrintQueue(cfg, db, settings),
		mcp:      mcpCfg,
	}
	return s, nil
}

func (s *Server) Start() {
	s.queue.Start()
}

// StartMCP 启动供外部 AI 客户端/本机进程访问的 Streamable HTTP MCP 服务（仅暴露 /mcp）。
func (s *Server) StartMCP(addr string) error {
	if strings.TrimSpace(addr) == "" {
		addr = defaultMcpListenAddr()
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		s.mcpListenErrMsg = err.Error()
		return err
	}
	s.mcpListenErrMsg = ""
	s.mcpListenAddr = ln.Addr().String()
	srv := s.mcpHTTPServer(addr)
	s.mcpHTTP = srv
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("[mcp] HTTP 服务异常退出: %v", err)
		}
	}()
	return nil
}

func (s *Server) Close() {
	if s.mcpHTTP != nil {
		_ = s.mcpHTTP.Close()
	}
	s.queue.Stop()
	_ = s.db.Close()
}

func defaultMcpListenAddr() string {
	if v := strings.TrimSpace(os.Getenv("MCP_LISTEN")); v != "" {
		return v
	}
	return "127.0.0.1:3000"
}

func (s *Server) mcpEndpointURL() string {
	if v := strings.TrimSpace(os.Getenv("MCP_PUBLIC_URL")); v != "" {
		if strings.HasSuffix(v, "/mcp") {
			return v
		}
		return strings.TrimRight(v, "/") + "/mcp"
	}
	hostPort := s.mcpListenAddr
	if hostPort == "" {
		hostPort = defaultMcpListenAddr()
	}
	host, port, err := net.SplitHostPort(hostPort)
	if err == nil {
		if host == "" || host == "0.0.0.0" || host == "::" || host == "[::]" {
			host = "127.0.0.1"
		}
		return "http://" + net.JoinHostPort(host, port) + "/mcp"
	}
	return "http://" + hostPort + "/mcp"
}

type apiError struct {
	Status  int
	Message string
}

func (e *apiError) Error() string { return e.Message }

func httpErr(status int, msg string) error {
	return &apiError{Status: status, Message: msg}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func writeError(w http.ResponseWriter, err error) {
	var ae *apiError
	if errors.As(err, &ae) {
		writeJSON(w, ae.Status, map[string]any{"error": ae.Message})
		return
	}
	var se *sqlError
	if errors.As(err, &se) {
		writeJSON(w, se.Status, map[string]any{"error": se.Message})
		return
	}
	writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "服务器内部错误"})
}

type sqlError struct {
	Status  int
	Message string
}

func (e *sqlError) Error() string { return e.Message }

func readJSONBody(r *http.Request, dst any) error {
	const maxBody = 40 * 1024 * 1024
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil {
		return httpErr(http.StatusBadRequest, "读取请求内容失败")
	}
	if len(body) > maxBody {
		return httpErr(http.StatusRequestEntityTooLarge, "请求内容过大")
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		body = []byte("{}")
	}
	if err := json.Unmarshal(body, dst); err != nil {
		return httpErr(http.StatusBadRequest, "请求 JSON 格式错误")
	}
	return nil
}

func readJSONMap(r *http.Request) (map[string]any, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 40*1024*1024+1))
	if err != nil {
		return nil, httpErr(http.StatusBadRequest, "读取请求内容失败")
	}
	if len(body) > 40*1024*1024 {
		return nil, httpErr(http.StatusRequestEntityTooLarge, "请求内容过大")
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return map[string]any{}, nil
	}
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, httpErr(http.StatusBadRequest, "请求 JSON 格式错误")
	}
	if out == nil {
		out = map[string]any{}
	}
	return out, nil
}

func pathID(r *http.Request, key string) (int64, error) {
	raw := r.PathValue(key)
	var id int64
	if _, err := fmt.Sscanf(raw, "%d", &id); err != nil || id <= 0 {
		return 0, httpErr(http.StatusNotFound, "资源不存在")
	}
	// 严格校验为纯数字
	for _, c := range raw {
		if c < '0' || c > '9' {
			return 0, httpErr(http.StatusNotFound, "资源不存在")
		}
	}
	return id, nil
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.handleHealth)

	mux.HandleFunc("GET /api/templates", s.handleTemplatesList)
	mux.HandleFunc("GET /api/templates/categories", s.handleTemplateCategories)
	mux.HandleFunc("POST /api/templates", s.handleTemplateCreate)
	mux.HandleFunc("POST /api/templates/import", s.handleTemplateImport)
	mux.HandleFunc("POST /api/templates/reorder", s.handleTemplateReorder)
	mux.HandleFunc("GET /api/templates/{id}", s.handleTemplateGet)
	mux.HandleFunc("PUT /api/templates/{id}", s.handleTemplateUpdate)
	mux.HandleFunc("DELETE /api/templates/{id}", s.handleTemplateDelete)
	mux.HandleFunc("POST /api/templates/{id}/duplicate", s.handleTemplateDuplicate)
	mux.HandleFunc("GET /api/templates/{id}/versions", s.handleTemplateVersions)
	mux.HandleFunc("POST /api/templates/{id}/versions/{vid}/restore", s.handleTemplateRestore)

	mux.HandleFunc("GET /api/datasources", s.handleDataSourcesList)
	mux.HandleFunc("POST /api/datasources", s.handleDataSourceCreate)
	mux.HandleFunc("POST /api/datasources/import-csv", s.handleDataSourceImportCSV)
	mux.HandleFunc("GET /api/datasources/{id}", s.handleDataSourceGet)
	mux.HandleFunc("PUT /api/datasources/{id}", s.handleDataSourceUpdate)
	mux.HandleFunc("DELETE /api/datasources/{id}", s.handleDataSourceDelete)

	mux.HandleFunc("GET /api/uploads", s.handleUploadsList)
	mux.HandleFunc("POST /api/uploads", s.handleUploadCreate)
	mux.HandleFunc("DELETE /api/uploads/{name}", s.handleUploadDelete)

	mux.HandleFunc("GET /api/settings", s.handleSettingsGet)
	mux.HandleFunc("PUT /api/settings", s.handleSettingsUpdate)

	mux.HandleFunc("GET /api/mcp/config", s.handleMcpConfigGet)
	mux.HandleFunc("PUT /api/mcp/config", s.handleMcpConfigUpdate)
	mux.HandleFunc("/mcp", s.handleMcpRequest)

	mux.HandleFunc("POST /api/print", s.handlePrint)
	mux.HandleFunc("GET /api/print-jobs", s.handlePrintJobsList)
	mux.HandleFunc("GET /api/print-jobs/{id}", s.handlePrintJobGet)
	mux.HandleFunc("GET /api/print-jobs/{id}/payload", s.handlePrintJobPayload)
	mux.HandleFunc("POST /api/print-jobs/{id}/retry", s.handlePrintJobRetry)
	mux.HandleFunc("POST /api/export/pdf", s.handleExportPDF)
	mux.HandleFunc("POST /api/export/image", s.handleExportImage)

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "接口不存在"})
	})

	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /uploads/{name}", s.handleUploadServe)
	mux.Handle("/", s.staticHandler())

	return s.middleware(mux)
}

func (s *Server) staticHandler() http.Handler {
	fsys := frontendFS()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.NotFound(w, r)
			return
		}
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p == "" {
			p = "index.html"
		}
		p = path.Clean("/" + p)
		p = strings.TrimPrefix(p, "/")
		if p == "" || strings.HasPrefix(p, "../") || p == ".." {
			http.NotFound(w, r)
			return
		}
		if p == "fonts/NotoSansSC-Regular.ttf" || p == "fonts/NotoSansSC-Bold.ttf" {
			if err := decodeEmbeddedFonts(); err != nil {
				http.Error(w, "字体加载失败", http.StatusInternalServerError)
				return
			}
			data := fontRegularBytes
			if p == "fonts/NotoSansSC-Bold.ttf" {
				data = fontBoldBytes
			}
			w.Header().Set("Content-Type", "font/ttf")
			w.Header().Set("Cache-Control", "public, max-age=604800")
			w.WriteHeader(http.StatusOK)
			if r.Method != http.MethodHead {
				_, _ = w.Write(data)
			}
			return
		}
		candidates := []string{p}
		if !strings.Contains(path.Base(p), ".") {
			candidates = append(candidates, p+".html")
		}
		for _, cand := range candidates {
			if !fs.ValidPath(cand) {
				continue
			}
			f, err := fsys.Open(cand)
			if err != nil {
				continue
			}
			info, statErr := f.Stat()
			if statErr != nil || info.IsDir() {
				f.Close()
				continue
			}
			data, readErr := io.ReadAll(f)
			f.Close()
			if readErr != nil {
				continue
			}
			ext := strings.ToLower(filepath.Ext(cand))
			ctype := mime.TypeByExtension(ext)
			if ctype == "" {
				ctype = http.DetectContentType(data)
			}
			if ext == ".js" || ext == ".mjs" {
				ctype = "text/javascript; charset=utf-8"
			} else if ext == ".css" {
				ctype = "text/css; charset=utf-8"
			} else if ext == ".html" {
				ctype = "text/html; charset=utf-8"
			}
			w.Header().Set("Content-Type", ctype)
			if ext == ".html" || ext == ".js" || ext == ".css" || ext == ".svg" {
				w.Header().Set("Cache-Control", "no-cache")
			} else if ext == ".ttf" || ext == ".woff2" {
				w.Header().Set("Cache-Control", "public, max-age=604800")
			}
			w.WriteHeader(http.StatusOK)
			if r.Method != http.MethodHead {
				_, _ = w.Write(data)
			}
			return
		}
		http.NotFound(w, r)
	})
}

func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		defer func() {
			if rec := recover(); rec != nil {
				fmt.Fprintf(os.Stderr, "[server error] %s %s: %v\n", r.Method, r.URL.Path, rec)
				if strings.HasPrefix(r.URL.Path, "/api/") {
					writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "服务器内部错误"})
				} else {
					http.Error(w, "服务器内部错误", http.StatusInternalServerError)
				}
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"name":    "label-editor",
		"time":    nowISO(),
		"version": "1.0.4",
	})
}
