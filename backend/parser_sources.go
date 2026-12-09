package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
)

// Джерела вакансій: список і описи — розділ "sources" у parsers/config.json,
// увімкнення/вимкнення з інтерфейсу — settings «parser_sources» (перекриває "enabled" з конфігу).

const parserSourcesKey = "parser_sources"

type ParserSource struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Region  string `json:"region"`
	About   string `json:"about"`
	Enabled bool   `json:"enabled"`
}

// parserSources — джерела в порядку з config.json, з урахуванням перемикачів з інтерфейсу.
func (a *App) parserSources() []ParserSource {
	raw, err := os.ReadFile(filepath.Join(a.cfg.ParsersDir, "config.json"))
	if err != nil {
		return nil
	}
	var cfg struct {
		Sources json.RawMessage `json:"sources"`
	}
	if json.Unmarshal(raw, &cfg) != nil || len(cfg.Sources) == 0 {
		return nil
	}
	// Map у Go губить порядок ключів, тож читаємо об'єкт по токенах.
	dec := json.NewDecoder(bytes.NewReader(cfg.Sources))
	if _, err := dec.Token(); err != nil { // {
		return nil
	}
	overrides := getSetting(a.db, parserSourcesKey, map[string]bool{})
	var out []ParserSource
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		key, _ := tok.(string)
		var s struct {
			Label, Region, About string
			Enabled              *bool
		}
		if err := dec.Decode(&s); err != nil {
			break
		}
		on := s.Enabled == nil || *s.Enabled
		if v, ok := overrides[key]; ok {
			on = v
		}
		if s.Label == "" {
			s.Label = key
		}
		out = append(out, ParserSource{Key: key, Label: s.Label, Region: s.Region, About: s.About, Enabled: on})
	}
	return out
}

func (a *App) enabledSources() []string {
	var out []string
	for _, s := range a.parserSources() {
		if s.Enabled {
			out = append(out, s.Key)
		}
	}
	return out
}

type sourceRunStat struct {
	At       string `json:"at"`
	Found    int    `json:"found"`
	Inserted int    `json:"inserted"`
	Error    string `json:"error"`
}

// GET /api/parsers/sources — джерела, скільки вакансій із кожного в базі й підсумок останнього запуску.
func (a *App) handleParserSources(w http.ResponseWriter, r *http.Request) {
	counts := map[string]int{}
	if rows, err := a.db.Query(`SELECT source, COUNT(*) FROM (SELECT source FROM vacancies UNION ALL SELECT source FROM vacancy_links) GROUP BY source`); err == nil {
		for rows.Next() {
			var s string
			var n int
			if rows.Scan(&s, &n) == nil {
				counts[s] = n
			}
		}
		rows.Close()
	}
	last := map[string]sourceRunStat{}
	if rows, err := a.db.Query(`SELECT finished_at, sources FROM parser_runs WHERE finished_at <> '' ORDER BY id DESC LIMIT 60`); err == nil {
		for rows.Next() {
			var at, raw string
			if rows.Scan(&at, &raw) != nil {
				continue
			}
			var per map[string]sourceRunStat
			if json.Unmarshal([]byte(raw), &per) != nil {
				continue
			}
			for k, st := range per {
				if _, seen := last[k]; !seen {
					st.At = at
					last[k] = st
				}
			}
		}
		rows.Close()
	}
	type item struct {
		ParserSource
		Vacancies int            `json:"vacancies"`
		Last      *sourceRunStat `json:"last"`
	}
	out := []item{}
	for _, s := range a.parserSources() {
		it := item{ParserSource: s, Vacancies: counts[s.Key]}
		if st, ok := last[s.Key]; ok {
			it.Last = &st
		}
		out = append(out, it)
	}
	writeJSON(w, out)
}

// PUT /api/parsers/sources/{key} {enabled} — увімкнути або вимкнути джерело для автоматичних запусків.
func (a *App) handlePutParserSource(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	var in struct {
		Enabled bool `json:"enabled"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	found := false
	for _, s := range a.parserSources() {
		if s.Key == key {
			found = true
		}
	}
	if !found {
		badRequest(w, "невідоме джерело: "+key)
		return
	}
	overrides := getSetting(a.db, parserSourcesKey, map[string]bool{})
	overrides[key] = in.Enabled
	if err := putSetting(a.db, parserSourcesKey, overrides); err != nil {
		httpError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
