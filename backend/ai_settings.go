package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// Ключі Gemini і Claude API та назви моделей зберігаються в базі (settings, ключ
// "ai") і редагуються в адмінці. При першому старті їх переносимо з .env, далі
// .env для них не читається. Ключі ніколи не повертаються в інтерфейс повністю.

type AISettings struct {
	Provider        string           `json:"provider"`      // застаріле: хто пише першим (gemini | anthropic), до появи Order
	CVOrder         []ChainItem      `json:"cv_order"`      // хто пише CV (персональні дані)
	CompanyOrder    []ChainItem      `json:"company_order"` // хто оцінює компанії (публічні дані)
	GeminiKey       string           `json:"gemini_key"`
	AnthropicKey    string           `json:"anthropic_key"`
	GeminiModel     string           `json:"gemini_model"`
	GeminiFallback  []string         `json:"gemini_fallbacks"`
	CompanyModel    string           `json:"company_model"`
	CompanyFallback []string         `json:"company_fallbacks"`
	AnthropicModel  string           `json:"anthropic_model"`
	SearchKey       string           `json:"search_key"` // Brave Search API — пошук рекрутерів
	SerperKey       string           `json:"serper_key"` // serper.dev (Google) — пошук рекрутерів, має перевагу над Brave
	Custom          []CustomProvider `json:"custom"`
}

// CustomProvider — будь-який OpenAI-сумісний API (OpenRouter, Groq, Ollama…):
// адреса, ключ і моделі по черзі — для CV і окремо для оцінки компаній.
type CustomProvider struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	BaseURL       string   `json:"base_url"` // https://openrouter.ai/api/v1
	Key           string   `json:"key"`
	Models        []string `json:"models"`
	CompanyModels []string `json:"company_models"` // порожньо — ті самі, що для CV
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
	c.Custom, c.CVOrder, c.CompanyOrder = s.Custom, s.CVOrder, s.CompanyOrder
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
		"cv_order":          orderView(c, c.cvOrder(), false),
		"company_order":     orderView(c, c.companyOrder(), true),
		"gemini_key":        maskKey(s.GeminiKey),
		"anthropic_key":     maskKey(s.AnthropicKey),
		"search_key":        maskKey(s.SearchKey),
		"serper_key":        maskKey(s.SerperKey),
		"search_provider":   s.searchProvider(),
		"gemini_model":      s.GeminiModel,
		"gemini_fallbacks":  nz(s.GeminiFallback),
		"company_model":     s.CompanyModel,
		"company_fallbacks": nz(s.CompanyFallback),
		"anthropic_model":   s.AnthropicModel,
		"custom":            customView(s.Custom),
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

// orderView — провайдери задачі за пріоритетом: on — увімкнений для задачі, ready — є ключ і моделі.
func orderView(c Config, items []ChainItem, lite bool) []map[string]any {
	out := []map[string]any{}
	for _, it := range items {
		name := map[string]string{"gemini": "Gemini", "anthropic": "Claude"}[it.ID]
		if p := c.custom(it.ID); p != nil {
			name = p.Name
		}
		out = append(out, map[string]any{"id": it.ID, "name": name, "on": it.On, "ready": c.usable(it.ID), "models": chainNames(c.steps(it.ID, lite))})
	}
	return out
}

func customView(list []CustomProvider) []map[string]any {
	out := []map[string]any{}
	for _, p := range list {
		cm := p.CompanyModels
		if cm == nil {
			cm = []string{}
		}
		out = append(out, map[string]any{
			"id": p.ID, "name": p.Name, "base_url": p.BaseURL, "key": maskKey(p.Key),
			"models": p.Models, "company_models": cm,
		})
	}
	return out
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
		CVOrder         *[]ChainItem `json:"cv_order"`
		CompanyOrder    *[]ChainItem `json:"company_order"`
		GeminiKey       *string      `json:"gemini_key"`
		AnthropicKey    *string      `json:"anthropic_key"`
		GeminiModel     *string      `json:"gemini_model"`
		GeminiFallback  *[]string    `json:"gemini_fallbacks"`
		CompanyModel    *string      `json:"company_model"`
		CompanyFallback *[]string    `json:"company_fallbacks"`
		AnthropicModel  *string      `json:"anthropic_model"`
		SearchKey       *string      `json:"search_key"`
		SerperKey       *string      `json:"serper_key"`
		Custom          *[]struct {
			ID            string   `json:"id"`
			Name          string   `json:"name"`
			BaseURL       string   `json:"base_url"`
			Key           *string  `json:"key"` // null — лишити як є
			Models        []string `json:"models"`
			CompanyModels []string `json:"company_models"`
		} `json:"custom"`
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
	if in.CVOrder != nil {
		s.CVOrder, s.Provider = *in.CVOrder, "" // порядок тепер задано явно
	}
	if in.CompanyOrder != nil {
		s.CompanyOrder = *in.CompanyOrder
	}
	str(&s.GeminiKey, in.GeminiKey)
	str(&s.AnthropicKey, in.AnthropicKey)
	str(&s.GeminiModel, in.GeminiModel)
	str(&s.CompanyModel, in.CompanyModel)
	str(&s.AnthropicModel, in.AnthropicModel)
	str(&s.SearchKey, in.SearchKey)
	str(&s.SerperKey, in.SerperKey)
	list(&s.GeminiFallback, in.GeminiFallback)
	list(&s.CompanyFallback, in.CompanyFallback)
	if in.Custom != nil {
		old := map[string]CustomProvider{}
		for _, p := range s.Custom {
			old[p.ID] = p
		}
		s.Custom = []CustomProvider{}
		for _, c := range *in.Custom {
			p := CustomProvider{
				ID: c.ID, Name: strings.TrimSpace(c.Name),
				BaseURL:       normBaseURL(c.BaseURL),
				Models:        splitList(strings.Join(c.Models, ",")),
				CompanyModels: splitList(strings.Join(c.CompanyModels, ",")),
			}
			// Ключ лишається, лише поки адреса та сама: інакше будь-хто в мережі (API без
			// авторизації) підмінив би адресу на свою і отримав ключ у заголовку перевірки.
			if o, ok := old[c.ID]; ok && o.BaseURL == p.BaseURL {
				p.Key = o.Key
			}
			if c.Key != nil {
				p.Key = strings.TrimSpace(*c.Key)
			}
			if p.Name == "" || !strings.HasPrefix(p.BaseURL, "http") {
				badRequest(w, "свій провайдер: потрібні назва й адреса http(s)://…")
				return
			}
			if p.ID == "" {
				p.ID = newCustomID(p.Name, s.Custom)
			} else if (Config{Custom: s.Custom}).custom("custom:"+p.ID) != nil {
				badRequest(w, "свій провайдер: id "+p.ID+" повторюється")
				return
			}
			s.Custom = append(s.Custom, p)
		}
	}
	if err := putSetting(a.db, aiSettingsKey, s); err != nil {
		httpError(w, err)
		return
	}
	a.setAI(s)
	a.tailorQ.Wake() // задачі, що чекали на ключ, можуть іти далі
	writeJSON(w, a.aiSettingsView())
}

// normBaseURL прибирає кінцевий / і /chat/completions, якщо вставили повну адресу.
func normBaseURL(u string) string {
	u = strings.TrimRight(strings.TrimSpace(u), "/")
	return strings.TrimRight(strings.TrimSuffix(u, "/chat/completions"), "/")
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

func newCustomID(name string, taken []CustomProvider) string {
	base := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if base == "" {
		base = "custom"
	}
	id := base
	for n := 2; (Config{Custom: taken}).custom("custom:"+id) != nil; n++ {
		id = fmt.Sprintf("%s-%d", base, n)
	}
	return id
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
		err = checkKey(ctx, needKey(s.GeminiKey), "https://generativelanguage.googleapis.com/v1beta/models?pageSize=1",
			map[string]string{"x-goog-api-key": s.GeminiKey})
	case "anthropic":
		err = checkKey(ctx, needKey(s.AnthropicKey), "https://api.anthropic.com/v1/models?limit=1",
			map[string]string{"x-api-key": s.AnthropicKey, "anthropic-version": "2023-06-01"})
	case "brave":
		err = checkKey(ctx, needKey(s.SearchKey), "https://api.search.brave.com/res/v1/web/search?q=test&count=1",
			map[string]string{"X-Subscription-Token": s.SearchKey, "Accept": "application/json"})
	case "serper":
		err = checkSerper(ctx, s.SerperKey)
	default:
		p := (Config{Custom: s.Custom}).custom(in.Provider)
		if p == nil {
			badRequest(w, "provider: gemini, anthropic або custom:<id>")
			return
		}
		// Список моделей OpenRouter відкритий і без ключа, тож ключ там перевіряє /key.
		url := p.BaseURL + "/models"
		if strings.Contains(p.BaseURL, "openrouter.ai") {
			url = p.BaseURL + "/key"
		}
		err = checkKey(ctx, nil, url, bearer(p.Key))
	}
	if err != nil {
		writeJSON(w, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

func bearer(key string) map[string]string {
	if key == "" {
		return nil // локальному серверу (Ollama, LM Studio) ключ не потрібен
	}
	return map[string]string{"Authorization": "Bearer " + key}
}

func needKey(key string) error {
	if key == "" {
		return errors.New("ключ не задано")
	}
	return nil
}

// checkKey робить GET url; keyErr — помилка, з якою не варто й пробувати (ключ не задано).
func checkKey(ctx context.Context, keyErr error, url string, headers map[string]string) error {
	if keyErr != nil {
		return keyErr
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

// searchProvider — чим шукати рекрутерів: Serper, якщо є його ключ, інакше Brave; "" — нічим.
func (s AISettings) searchProvider() string {
	switch {
	case s.SerperKey != "":
		return "serper"
	case s.SearchKey != "":
		return "brave"
	}
	return ""
}

// checkSerper — один пробний пошук (Serper не має безкоштовного запиту для перевірки ключа).
func checkSerper(ctx context.Context, key string) error {
	if key == "" {
		return errors.New("ключ не задано")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://google.serper.dev/search",
		strings.NewReader(`{"q":"test","num":1}`))
	if err != nil {
		return err
	}
	req.Header.Set("X-API-KEY", key)
	req.Header.Set("Content-Type", "application/json")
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
