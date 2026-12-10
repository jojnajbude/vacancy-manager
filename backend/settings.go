package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
)

func (a *App) handleGetFilters(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, getSetting(a.db, "filters", defaultFilters()))
}

func (a *App) handlePutFilters(w http.ResponseWriter, r *http.Request) {
	var f Filters
	if !readJSON(w, r, &f) {
		return
	}
	if f.WorkFormat == "" {
		f.WorkFormat = "any"
	}
	if err := putSetting(a.db, "filters", f); err != nil {
		httpError(w, err)
		return
	}
	writeJSON(w, f)
}

// POST /api/filters/preview — скільки нових вакансій дадуть фільтри, ще до збереження.
func (a *App) handlePreviewFilters(w http.ResponseWriter, r *http.Request) {
	var f Filters
	if !readJSON(w, r, &f) {
		return
	}
	list, err := a.newMatching(f)
	if err != nil {
		httpError(w, err)
		return
	}
	writeJSON(w, map[string]int{"count": len(list)})
}

func (a *App) handleGetGoals(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, getSetting(a.db, "goals", defaultGoals()))
}

func (a *App) handlePutGoals(w http.ResponseWriter, r *http.Request) {
	var g Goals
	if !readJSON(w, r, &g) {
		return
	}
	if err := putSetting(a.db, "goals", g); err != nil {
		httpError(w, err)
		return
	}
	writeJSON(w, g)
}

// parserConfig — частина parsers/config.json, потрібна інтерфейсу.
type parserConfig struct {
	Specializations map[string]struct {
		Label string `json:"label"`
	} `json:"specializations"`
	Technologies []string `json:"technologies"`
}

// GET /api/meta — довідники для панелі фільтрів.
func (a *App) handleMeta(w http.ResponseWriter, r *http.Request) {
	var cfg parserConfig
	if b, err := os.ReadFile(filepath.Join(a.cfg.ParsersDir, "config.json")); err == nil {
		_ = json.Unmarshal(b, &cfg)
	}
	type opt struct {
		Value string `json:"value"`
		Label string `json:"label"`
	}
	specs := []opt{}
	for k, v := range cfg.Specializations {
		specs = append(specs, opt{k, v.Label})
	}
	sort.Slice(specs, func(i, j int) bool { return specs[i].Label < specs[j].Label })

	cities := []string{"Ukraine", "Kyiv", "Lviv", "Kharkiv", "Odesa", "Dnipro", "Ivano-Frankivsk", "Vinnytsia",
		"Ternopil", "Zaporizhzhia", "Chernivtsi", "Uzhhorod", "Lutsk", "Rivne", "Poltava", "Zhytomyr", "Cherkasy",
		"Khmelnytskyi", "Mykolaiv", "Sumy", "Chernihiv"}
	countries := []string{"Ukraine", "Poland", "Germany", "EU", "USA", "Worldwide"}
	writeJSON(w, map[string]any{
		"specializations":  specs,
		"technologies":     cfg.Technologies,
		"office_locations": cities,
		"remote_countries": countries,
		"ai_enabled":       a.ai().AIProvider != "",
		"ai_provider":      a.ai().AIProvider,
		"ai_model":         a.ai().aiModel(),
		"ai_fallbacks":     a.ai().aiFallbacks(),
		"company_model":    firstModel(a.ai().companyChain()),
		"company_ai":       len(a.ai().companyChain()) > 0,
		"cv_extract_model": firstModel(a.ai().cvLiteChain()),
		"tailor_batch":     a.cfg.TailorBatch,
		"company_batch":    a.cfg.CompanyBatch,
		"parse_interval":   a.cfg.ParseInterval.String(),
	})
}

func firstModel(ch []aiStep) string {
	if len(ch) > 0 {
		return ch[0].Model
	}
	return ""
}
