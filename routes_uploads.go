package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"image"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var uploadAllowedExt = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".bmp": true, ".webp": true,
}
var uploadNameRe = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

func (s *Server) handleUploadsList(w http.ResponseWriter, r *http.Request) {
	out := []map[string]any{}
	entries, err := os.ReadDir(s.cfg.UploadDir)
	if err != nil {
		writeJSON(w, http.StatusOK, out)
		return
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !uploadAllowedExt[strings.ToLower(filepath.Ext(name))] {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		out = append(out, map[string]any{
			"name":       name,
			"url":        "/uploads/" + name,
			"size":       info.Size(),
			"uploadedAt": info.ModTime().UTC().Format("2006-01-02T15:04:05.000Z"),
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i]["uploadedAt"].(string) > out[j]["uploadedAt"].(string)
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleUploadCreate(w http.ResponseWriter, r *http.Request) {
	const maxSize = 15 * 1024 * 1024
	body, err := io.ReadAll(io.LimitReader(r.Body, maxSize+1))
	if err != nil {
		writeError(w, httpErr(http.StatusBadRequest, "读取上传内容失败"))
		return
	}
	if len(body) == 0 {
		writeError(w, httpErr(http.StatusBadRequest, "上传内容为空"))
		return
	}
	if len(body) > maxSize {
		writeError(w, httpErr(http.StatusBadRequest, "图片过大（最大 15MB）"))
		return
	}
	rawHeader := r.Header.Get("X-File-Name")
	origName := rawHeader
	if rawHeader != "" {
		if decoded, err := url.PathUnescape(rawHeader); err == nil {
			origName = decoded
		}
	}
	origName = strings.ReplaceAll(origName, "\\", "/")
	origName = filepath.Base(origName)
	if origName == "" || origName == "." || origName == "/" {
		origName = "image"
	}
	ext := strings.ToLower(filepath.Ext(origName))
	if !uploadAllowedExt[ext] {
		ext = ".png"
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(body))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		writeError(w, httpErr(http.StatusBadRequest, "无法识别的图片文件，仅支持 PNG / JPG / GIF / BMP / WEBP"))
		return
	}
	randBytes := make([]byte, 5)
	_, _ = rand.Read(randBytes)
	name := "img_" + strconv.FormatInt(time.Now().UnixMilli(), 36) + "_" + hex.EncodeToString(randBytes) + ext
	if err := os.WriteFile(filepath.Join(s.cfg.UploadDir, name), body, 0o644); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"url":    "/uploads/" + name,
		"name":   origName,
		"width":  cfg.Width,
		"height": cfg.Height,
		"size":   len(body),
	})
}

func (s *Server) handleUploadDelete(w http.ResponseWriter, r *http.Request) {
	name := filepath.Base(r.PathValue("name"))
	if name == "" || name == "." || !uploadNameRe.MatchString(name) {
		writeError(w, httpErr(http.StatusBadRequest, "文件名无效"))
		return
	}
	full := filepath.Join(s.cfg.UploadDir, name)
	if _, err := os.Stat(full); err == nil {
		_ = os.Remove(full)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleUploadServe(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if name == "" || filepath.Base(name) != name || !uploadNameRe.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	full := filepath.Join(s.cfg.UploadDir, name)
	if info, err := os.Stat(full); err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=604800")
	http.ServeFile(w, r, full)
}
