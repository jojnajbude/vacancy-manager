package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
)

// Ключі Gemini і Claude API та назви моделей зберігаються в базі (settings, ключ
// "ai") і редагуються в адмінці. При першому старті їх переносимо з .env, далі
// .env для них не читається. Ключі ніколи не повертаються в інтерфейс повністю.

type AISettings struct {
	Provider        string   `json:"provider"` // "" — автоматично (Gemini, якщо є ключ) | gemini | anthropic
	GeminiKey       string   `json:"gemini_key"`
	AnthropicKey    string   `json:"anthropic_key"`
	GeminiModel     string   `json:"gemini_model"`
	GeminiFallback  []string `json:"gemini_fallbacks"`
	CompanyModel    string   `json:"company_model"`
	CompanyFallback []string `json:"company_fallbacks"`
	AnthropicModel  string   `json:"anthropic_model"`
}

const aiSettingsKey = "ai"

// Стандартні моделі — коли поле в адмінці порожнє.
const (
	defGeminiModel    = "gemini-3.8-flash"
	defCompanyModel   = "gemini-3.1-flash-lite"
	defAnthropicModel = "claude-sonnet-5-5"
)

var (
	defGeminiFallback  = []string{"gemini-3.5-flash", "gemini-3.5-flash-lite"}
	defCompanyFallback = []string{"gemini-3.5-flash-lite"}
)

// aiFromEnv — те, що було задано в .env (для першого перенесення в базу).
func aiFromEnv(c Config) AISettings {
	return AISettings{
		Provider: strings.Replace(c.AIProviderEnv, "claude", "anthropic", 1), GeminiKey: c.GeminiKey, AnthropicKey: c.AnthropicKey,
		GeminiModel: c.GeminiModel, GeminiFallback: c.GeminiFallback,
		CompanyModel: c.CompanyModel, CompanyFallback: c.CompanyFallback, AnthropicModel: c.AnthropicModel,
	}
}

// apply накладає налаштування з бази на конфіг і заново обирає провайдера.
func (s AISettings) apply(c Config) Config {
	c.GeminiKey, c.AnthropicKey = s.GeminiKey, s.AnthropicKey
	c.AIProvider = s.Provider
	c.GeminiModel = or(s.GeminiModel, defGeminiModel)
	c.GeminiFallback = s.GeminiFallback
	c.CompanyModel = or(s.CompanyModel, defCompanyModel)
	c.CompanyFallback = s.CompanyFallback
	c.AnthropicModel = or(s.AnthropicModel, defAnthropicModel)
	return c.withProvider()
}

func or(s, def string) string {
	if s = strings.TrimSpace(s); s != "" {
		return s
	}
	return def
}

// ai — актуальний конфіг агента (ключі й моделі з бази).
func (a *App) ai() Config {
	a.aiMu.RLock()
	defer a.aiMu.RUnlock()
	if a.aiCfg == nil {
		return a.cfg
	}
	return *a.aiCfg
}

func (a *App) aiSettings() (AISettings, bool) {
	var raw string
	if err := a.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, aiSettingsKey).Scan(&raw); err != nil {
		return AISettings{}, false
	}
	var s AISettings
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		log.Printf("ai settings: %v", err)
		return AISettings{}, false
	}
	return s, true
}

// loadAI читає налаштування з бази; якщо їх ще немає — переносить з .env.
func (a *App) loadAI() error {
	s, ok := a.aiSettings()
	if !ok {
		s = aiFromEnv(a.cfg)
		if err := putSetting(a.db, aiSettingsKey, s); err != nil {
			return err
		}
		if s.GeminiKey != "" || s.AnthropicKey != "" {
			log.Printf("AI: ключі з .env перенесено в базу — далі їх можна міняти в адмінці («Налаштування»), а з .env видалити")
		}
	}
	a.setAI(s)
	return nil
}

func (a *App) setAI(s AISettings) {
	cfg := s.apply(a.cfg)
	a.aiMu.Lock()
	a.aiCfg = &cfg
	a.aiMu.Unlock()
}

// ---------- HTTP ----------

type keyView struct {
	Set  bool   `json:"set"`
	Hint string `json:"hint"` // останні 4 символи
}

func maskKey(k string) keyView {
	if k == "" {
		return keyView{}
	}
	h := k
	if len(h) > 4 {
		h = h[len(h)-4:]
	}
	return keyView{true, "…" + h}
}

func (a *App) aiSettingsView() map[string]any {
	s, _ := a.aiSettings()
	c := a.ai()
	nz := func(l []string) []string {
		if l == nil {
			return []string{}
		}
		return l
	}
	return map[string]any{
		"provider":          s.Provider,
		"gemini_key":        maskKey(s.GeminiKey),
		"anthropic_key":     maskKey(s.AnthropicKey),
		"gemini_model":      s.GeminiModel,
		"gemini_fallbacks":  nz(s.GeminiFallback),
		"company_model":     s.CompanyModel,
		"company_fallbacks": nz(s.CompanyFallback),
		"anthropic_model":   s.AnthropicModel,
		"defaults": map[string]any{
			"gemini_model": defGeminiModel, "gemini_fallbacks": defGeminiFallback,
			"company_model": defCompanyModel, "company_fallbacks": defCompanyFallback, "anthropic_model": defAnthropicModel,
		},
		// що реально діє зараз
		"active_provider": c.AIProvider,
		"chain":           chainNames(c.aiChain()),
		"company_chain":   chainNames(c.companyChain()),
	}
}

func chainNames(steps []aiStep) []string {
	out := []string{}
	for _, s := range steps {
		out = append(out, s.Model)
	}
	return out
}

// GET /api/settings/ai
func (a *App) handleGetAI(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, a.aiSettingsView())
}

// PUT /api/settings/ai — ключ: не переданий (null) — лишається як є, "" — видалити.
func (a *App) handlePutAI(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Provider        *string   `json:"provider"`
		GeminiKey       *string   `json:"gemini_key"`
		AnthropicKey    *string   `json:"anthropic_key"`
		GeminiModel     *string   `json:"gemini_model"`
		GeminiFallback  *[]string `json:"gemini_fallbacks"`
		CompanyModel    *string   `json:"company_model"`
		CompanyFallback *[]string `json:"company_fallbacks"`
		AnthropicModel  *string   `json:"anthropic_model"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		badRequest(w, err.Error())
		return
	}
	s, _ := a.aiSettings()
	str := func(dst *string, v *string) {
		if v != nil {
			*dst = strings.TrimSpace(*v)
		}
	}
	list := func(dst *[]string, v *[]string) {
		if v != nil {
			*dst = splitList(strings.Join(*v, ","))
		}
	}
	str(&s.Provider, in.Provider)
	str(&s.GeminiKey, in.GeminiKey)
	str(&s.AnthropicKey, in.AnthropicKey)
	str(&s.GeminiModel, in.GeminiModel)
	str(&s.CompanyModel, in.CompanyModel)
	str(&s.AnthropicModel, in.AnthropicModel)
	list(&s.GeminiFallback, in.GeminiFallback)
	list(&s.CompanyFallback, in.CompanyFallback)
	switch s.Provider {
	case "", "gemini", "anthropic":
	default:
		badRequest(w, "provider: gemini, anthropic або порожньо")
		return
	}
	if err := putSetting(a.db, aiSettingsKey, s); err != nil {
		httpError(w, err)
		return
	}
	a.setAI(s)
	a.tailorQ.Wake() // задачі, що чекали на ключ, можуть іти далі
	writeJSON(w, a.aiSettingsView())
}

// POST /api/settings/ai/check {provider} — перевірити ключ запитом списку моделей.
// Це не генерація, тож ліміт запитів безкоштовного тарифу не витрачається.
func (a *App) handleCheckAI(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Provider string `json:"provider"`
	}
	json.NewDecoder(r.Body).Decode(&in)
	s, _ := a.aiSettings()
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	var err error
	switch in.Provider {
	case "gemini":
		err = checkKey(ctx, s.GeminiKey, "https://generativelanguage.googleapis.com/v1beta/models?pageSize=1",
			map[string]string{"x-goog-api-key": s.GeminiKey})
	case "anthropic":
		err = checkKey(ctx, s.AnthropicKey, "https://api.anthropic.com/v1/models?limit=1",
			map[string]string{"x-api-key": s.AnthropicKey, "anthropic-version": "2023-06-01"})
	default:
		badRequest(w, "provider: gemini або anthropic")
		return
	}
	if err != nil {
		writeJSON(w, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

func checkKey(ctx context.Context, key, url string, headers map[string]string) error {
	if key == "" {
		return errors.New("ключ не задано")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, shortErr(raw))
	}
	return nil
}
