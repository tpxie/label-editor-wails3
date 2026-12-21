package main

import "net/http"

func (s *Server) settingsPayload() map[string]any {
	cur := s.settings.Get()
	defaultPrinter := ""
	printers, err := listSystemPrinters()
	if printers == nil {
		printers = []PrinterInfo{}
	}
	defaultPrinter = getSystemDefaultPrinter()
	if defaultPrinter == "" {
		for _, p := range printers {
			if p.IsDefault {
				defaultPrinter = p.Name
				break
			}
		}
	}
	for i := range printers {
		printers[i].IsDefault = printers[i].Name == defaultPrinter
	}
	out := map[string]any{
		"defaults":       DefaultSettingsValues,
		"printerName":    cur.PrinterName,
		"density":        cur.Density,
		"speed":          cur.Speed,
		"defaultDpi":     cur.DefaultDPI,
		"defaultCopies":  cur.DefaultCopies,
		"textMode":       cur.TextMode,
		"sequenceStart":  cur.SequenceStart,
		"printers":       printers,
		"defaultPrinter": defaultPrinter,
	}
	if err != nil {
		out["printersError"] = err.Error()
	}
	return out
}

func (s *Server) handleSettingsGet(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.settingsPayload())
}

func (s *Server) handleSettingsUpdate(w http.ResponseWriter, r *http.Request) {
	body, err := readJSONMap(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if _, err := s.settings.Update(body); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.settingsPayload())
}
