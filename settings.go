package main

import (
	"database/sql"
	"encoding/json"
	"math"
	"strings"
)

type Settings struct {
	PrinterName   string `json:"printerName"`
	Density       int    `json:"density"`
	Speed         int    `json:"speed"`
	DefaultDPI    int    `json:"defaultDpi"`
	DefaultCopies int    `json:"defaultCopies"`
	TextMode      string `json:"textMode"`
	SequenceStart int    `json:"sequenceStart"`
}

func defaultSettings() Settings {
	d := DefaultSettingsValues
	return Settings{
		PrinterName:   d.PrinterName,
		Density:       d.Density,
		Speed:         d.Speed,
		DefaultDPI:    d.DefaultDPI,
		DefaultCopies: d.DefaultCopies,
		TextMode:      d.TextMode,
		SequenceStart: d.SequenceStart,
	}
}

type SettingsService struct {
	db *sql.DB
}

func NewSettingsService(db *sql.DB) *SettingsService {
	return &SettingsService{db: db}
}

func (s *SettingsService) readRaw() map[string]any {
	out := map[string]any{}
	rows, err := s.db.Query("SELECT key, value FROM settings")
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var val sql.NullString
		if err := rows.Scan(&key, &val); err != nil {
			continue
		}
		if !val.Valid {
			out[key] = nil
			continue
		}
		var parsed any
		if err := json.Unmarshal([]byte(val.String), &parsed); err != nil {
			out[key] = val.String
		} else {
			out[key] = parsed
		}
	}
	return out
}

func (s *SettingsService) Get() Settings {
	raw := s.readRaw()
	out := defaultSettings()
	if v, ok := raw["printerName"]; ok && v != nil {
		out.PrinterName = strOf(v)
	}
	if f, ok := numericValue(raw["density"]); ok {
		out.Density = int(clampInt(math.Round(f), 0, 15))
	}
	if f, ok := numericValue(raw["speed"]); ok {
		out.Speed = int(clampInt(math.Round(f), 1, 6))
	}
	if f, ok := numericValue(raw["defaultDpi"]); ok {
		out.DefaultDPI = int(clampInt(math.Round(f), 150, 600))
	}
	if f, ok := numericValue(raw["defaultCopies"]); ok {
		out.DefaultCopies = int(clampInt(math.Round(f), 1, 999))
	}
	if f, ok := numericValue(raw["sequenceStart"]); ok {
		out.SequenceStart = int(clampInt(math.Round(f), 0, 999999999))
	}
	if v, ok := raw["textMode"]; ok && v != nil {
		if strOf(v) == "bitmap" {
			out.TextMode = "bitmap"
		} else {
			out.TextMode = "hybrid"
		}
	}
	return out
}

func clampInt(n float64, lo, hi int) float64 {
	if n < float64(lo) {
		return float64(lo)
	}
	if n > float64(hi) {
		return float64(hi)
	}
	return n
}

func (s *SettingsService) Update(patch map[string]any) (Settings, error) {
	if patch == nil {
		return s.Get(), nil
	}
	out := map[string]any{}
	if v, ok := patch["printerName"]; ok {
		name := strings.TrimSpace(strOf(v))
		r := []rune(name)
		if len(r) > 255 {
			name = string(r[:255])
		}
		out["printerName"] = name
	}
	if v, ok := patch["textMode"]; ok {
		mode := strings.TrimSpace(strOf(v))
		if mode != "hybrid" && mode != "bitmap" {
			mode = "hybrid"
		}
		out["textMode"] = mode
	}
	type numRule struct {
		key      string
		min, max float64
	}
	rules := []numRule{
		{"density", 0, 15},
		{"speed", 1, 6},
		{"defaultDpi", 150, 600},
		{"defaultCopies", 1, 999},
		{"sequenceStart", 0, 999999999},
	}
	for _, r := range rules {
		v, ok := patch[r.key]
		if !ok {
			continue
		}
		f, ok := numericValue(v)
		if !ok {
			continue
		}
		f = math.Round(f)
		f = clampInt(f, int(r.min), int(r.max))
		out[r.key] = int(f)
	}
	if len(out) > 0 {
		tx, err := s.db.Begin()
		if err != nil {
			return Settings{}, err
		}
		stmt, err := tx.Prepare("INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value")
		if err != nil {
			tx.Rollback()
			return Settings{}, err
		}
		for k, v := range out {
			b, _ := json.Marshal(v)
			if _, err := stmt.Exec(k, string(b)); err != nil {
				stmt.Close()
				tx.Rollback()
				return Settings{}, err
			}
		}
		stmt.Close()
		if err := tx.Commit(); err != nil {
			return Settings{}, err
		}
	}
	return s.Get(), nil
}
