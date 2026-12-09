package main

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type Config struct {
	Port           string
	DataDir        string
	ParsersDir     string
	FrontendDist   string
	Python         string
	ParseInterval  time.Duration
	DisableParsers bool
	AnthropicKey   string
	AnthropicModel string
	PromptsDir     string
	GeminiKey      string
	GeminiModel    string
	GeminiFallback []string // запасні моделі Gemini, по черзі
	AIProvider     string   // gemini | anthropic | "" (агент вимкнений)
	AIProviderEnv  string   // AI_PROVIDER з .env як є (для перенесення в базу)

	CompanyModel      string   // окрема модель для оцінки компаній (у Flash Lite великий денний ліміт)
	CompanyFallback   []string // її запасні моделі
	TailorBatch       int      // скільки вакансій агент адаптує одним запитом
	CompanyBatch      int      // скільки компаній оцінюється одним запитом
	AutoRateCompanies bool     // після парсингу ставити в чергу оцінку нових компаній
}

type App struct {
	cfg     Config
	db      *sql.DB
	sched   *Scheduler
	tailorQ *TailorQueue

	aiMu  sync.RWMutex
	aiCfg *Config // ключі й моделі з бази (див. ai_settings.go)
}

// loadDotEnv читає KEY=VALUE з .env (не перезаписує вже задані змінні).
func loadDotEnv(paths ...string) {
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			k, v, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			k, v = strings.TrimSpace(k), strings.Trim(strings.TrimSpace(v), `"'`)
			if _, set := os.LookupEnv(k); !set {
				os.Setenv(k, v)
			}
		}
		f.Close()
		return
	}
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func loadConfig() Config {
	loadDotEnv(".env", "../.env")
	root := env("PROJECT_ROOT", "..")
	interval, err := time.ParseDuration(env("PARSE_INTERVAL", "4h"))
	if err != nil || interval < time.Minute {
		interval = 4 * time.Hour
	}
	abs := func(p string) string {
		if a, err := filepath.Abs(p); err == nil {
			return a
		}
		return p
	}
	return Config{
		Port:           env("PORT", "8080"),
		DataDir:        abs(env("DATA_DIR", filepath.Join(root, "data"))),
		ParsersDir:     abs(env("PARSERS_DIR", filepath.Join(root, "parsers"))),
		FrontendDist:   abs(env("FRONTEND_DIST", filepath.Join(root, "frontend", "dist"))),
		Python:         env("PYTHON", "python3"),
		ParseInterval:  interval,
		DisableParsers: env("DISABLE_PARSERS", "") == "1",
		AnthropicKey:   os.Getenv("ANTHROPIC_API_KEY"),
		AnthropicModel: env("ANTHROPIC_MODEL", "claude-sonnet-5-5"),
		PromptsDir:     abs(env("PROMPTS_DIR", filepath.Join(root, "prompts"))),
		GeminiKey:      os.Getenv("GEMINI_API_KEY"),
		GeminiModel:    env("GEMINI_MODEL", "gemini-3.8-flash"),
		GeminiFallback: splitList(env("GEMINI_FALLBACK_MODELS", "gemini-3.5-flash,gemini-3.5-flash-lite")),
		AIProvider:     strings.ToLower(os.Getenv("AI_PROVIDER")),
		AIProviderEnv:  strings.ToLower(os.Getenv("AI_PROVIDER")),

		CompanyModel:      env("COMPANY_MODEL", "gemini-3.1-flash-lite"),
		CompanyFallback:   splitList(env("COMPANY_FALLBACK_MODELS", "gemini-3.5-flash-lite")),
		TailorBatch:       envInt("TAILOR_BATCH_SIZE", 15, 1, 30),
		CompanyBatch:      envInt("COMPANY_BATCH_SIZE", 10, 1, 25),
		AutoRateCompanies: env("AUTO_RATE_COMPANIES", "1") != "0",
	}.withProvider()
}

// withProvider обирає модель для агента: явно з AI_PROVIDER, інакше
// Gemini, якщо є його ключ, далі Claude. Без ключа агент вимкнений.
func (c Config) withProvider() Config {
	switch c.AIProvider {
	case "gemini":
		if c.GeminiKey == "" {
			c.AIProvider = ""
		}
	case "anthropic", "claude":
		c.AIProvider = "anthropic"
		if c.AnthropicKey == "" {
			c.AIProvider = ""
		}
	default:
		switch {
		case c.GeminiKey != "":
			c.AIProvider = "gemini"
		case c.AnthropicKey != "":
			c.AIProvider = "anthropic"
		default:
			c.AIProvider = ""
		}
	}
	return c
}

type aiStep struct{ Provider, Model string }

// aiChain — порядок моделей для агента: основний провайдер, потім запасний.
// Gemini — це основна модель і GEMINI_FALLBACK_MODELS (у кожної свій безкоштовний ліміт).
func (c Config) aiChain() []aiStep {
	gemini := func() []aiStep {
		if c.GeminiKey == "" {
			return nil
		}
		steps := []aiStep{{"gemini", c.GeminiModel}}
		for _, m := range c.GeminiFallback {
			if m != c.GeminiModel {
				steps = append(steps, aiStep{"gemini", m})
			}
		}
		return steps
	}
	var claude []aiStep
	if c.AnthropicKey != "" {
		claude = []aiStep{{"anthropic", c.AnthropicModel}}
	}
	switch c.AIProvider {
	case "gemini":
		return append(gemini(), claude...)
	case "anthropic":
		return append(claude, gemini()...)
	}
	return nil
}

// aiFallbacks — назви запасних моделей для інтерфейсу.
func (c Config) aiFallbacks() []string {
	out := []string{}
	for i, st := range c.aiChain() {
		if i > 0 {
			out = append(out, st.Model)
		}
	}
	return out
}

// companyChain — моделі для оцінки компаній: COMPANY_MODEL і COMPANY_FALLBACK_MODELS,
// а Claude — лише якщо Gemini недоступний. Основні моделі CV тут не витрачаємо.
func (c Config) companyChain() []aiStep {
	if c.AIProvider == "" {
		return nil
	}
	if c.GeminiKey == "" {
		return c.aiChain()
	}
	steps := []aiStep{{"gemini", c.CompanyModel}}
	for _, m := range c.CompanyFallback {
		if m != c.CompanyModel {
			steps = append(steps, aiStep{"gemini", m})
		}
	}
	if c.AnthropicKey != "" {
		steps = append(steps, aiStep{"anthropic", c.AnthropicModel})
	}
	return steps
}

func envInt(key string, def, min, max int) int {
	n, err := strconv.Atoi(os.Getenv(key))
	if err != nil {
		return def
	}
	if n < min {
		return min
	}
	if n > max {
		return max
	}
	return n
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// aiModel — назва моделі активного провайдера (для інтерфейсу й логів).
func (c Config) aiModel() string {
	switch c.AIProvider {
	case "gemini":
		return c.GeminiModel
	case "anthropic":
		return c.AnthropicModel
	}
	return ""
}

func main() {
	cfg := loadConfig()
	db, err := openDB(cfg.DataDir)
	if err != nil {
		log.Fatalf("db: %v", err)
	}
	defer db.Close()

	app := &App{cfg: cfg, db: db}
	app.sched = newScheduler(app)
	app.tailorQ = newTailorQueue(app)
	if err := app.loadAI(); err != nil {
		log.Fatalf("ai settings: %v", err)
	}

	srv := &http.Server{Addr: ":" + cfg.Port, Handler: app.routes()}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		log.Printf("Vacancy manager: http://localhost:%s  (дані: %s)", cfg.Port, cfg.DataDir)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()
	if err := app.tailorQ.Start(ctx); err != nil {
		log.Fatalf("tailor queue: %v", err)
	}
	// Дублі, що лежать у базі з часів до vacancy_links, — до першого запуску парсерів.
	if n, err := mergeDuplicateVacancies(db); err != nil {
		log.Printf("dedupe: %v", err)
	} else if n > 0 {
		log.Printf("dedupe: %d duplicate vacancies merged into vacancy_links", n)
	}
	app.sched.Start(ctx, !cfg.DisableParsers)
	if cfg.DisableParsers {
		log.Printf("Автозапуск парсерів вимкнено (DISABLE_PARSERS=1), доступний ручний запуск")
	} else {
		log.Printf("Парсери запускаються кожні %s", cfg.ParseInterval)
	}
	<-ctx.Done()
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	srv.Shutdown(shutdown)
}

func (a *App) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, map[string]bool{"ok": true}) })

	mux.HandleFunc("GET /api/vacancies", a.handleListVacancies)
	mux.HandleFunc("POST /api/vacancies", a.handleCreateVacancy)
	mux.HandleFunc("GET /api/vacancies/{id}", a.handleGetVacancy)
	mux.HandleFunc("PATCH /api/vacancies/{id}", a.handlePatchVacancy)
	mux.HandleFunc("DELETE /api/vacancies/{id}", a.handleDeleteVacancy)
	mux.HandleFunc("POST /api/vacancies/{id}/contacts", a.handleCreateContact)
	mux.HandleFunc("POST /api/vacancies/{id}/tailor", a.handleTailor)
	mux.HandleFunc("GET /api/tailor/jobs", a.handleTailorJobs)
	mux.HandleFunc("POST /api/tailor/batch", a.handleTailorBatch)
	mux.HandleFunc("POST /api/companies/rate-new", a.handleRateNewCompanies)
	mux.HandleFunc("POST /api/pdf", a.handlePDF)
	mux.HandleFunc("GET /api/cv/profile", a.handleGetCVProfile)
	mux.HandleFunc("PUT /api/cv/profile", a.handlePutCVProfile)
	mux.HandleFunc("POST /api/cv/profile/extract", a.handleExtractCVProfile)
	mux.HandleFunc("GET /api/prompts", a.handlePrompts)
	mux.HandleFunc("PUT /api/prompts/{key}", a.handleSavePrompt)
	mux.HandleFunc("DELETE /api/prompts/{key}", a.handleResetPrompt)
	mux.HandleFunc("GET /api/settings/ai", a.handleGetAI)
	mux.HandleFunc("PUT /api/settings/ai", a.handlePutAI)
	mux.HandleFunc("POST /api/settings/ai/check", a.handleCheckAI)
	mux.HandleFunc("GET /api/vacancies/{id}/company", a.handleVacancyCompany)
	mux.HandleFunc("POST /api/vacancies/{id}/company/rate", a.handleRateCompany)
	mux.HandleFunc("POST /api/tailor/jobs/{id}/retry", a.handleTailorRetry)
	mux.HandleFunc("POST /api/tailor/jobs/dismiss", a.handleTailorDismissAll)
	mux.HandleFunc("POST /api/tailor/jobs/{id}/dismiss", a.handleTailorDismiss)
	mux.HandleFunc("GET /api/tailor/history", a.handleTailorHistory)
	mux.HandleFunc("DELETE /api/tailor/jobs/{id}", a.handleTailorDelete)
	mux.HandleFunc("PUT /api/contacts/{id}", a.handleUpdateContact)
	mux.HandleFunc("DELETE /api/contacts/{id}", a.handleDeleteContact)

	mux.HandleFunc("GET /api/documents", a.handleListDocuments)
	mux.HandleFunc("POST /api/documents", a.handleCreateDocument)
	mux.HandleFunc("PATCH /api/documents/{id}", a.handleUpdateDocument)
	mux.HandleFunc("DELETE /api/documents/{id}", a.handleDeleteDocument)
	mux.HandleFunc("GET /api/documents/{id}/file", a.handleDocumentFile)

	mux.HandleFunc("GET /api/tasks", a.handleListTasks)
	mux.HandleFunc("POST /api/tasks", a.handleCreateTask)
	mux.HandleFunc("PATCH /api/tasks/{id}", a.handleUpdateTask)
	mux.HandleFunc("DELETE /api/tasks/{id}", a.handleDeleteTask)

	mux.HandleFunc("GET /api/stats", a.handleStats)
	mux.HandleFunc("GET /api/meta", a.handleMeta)
	mux.HandleFunc("GET /api/settings/filters", a.handleGetFilters)
	mux.HandleFunc("PUT /api/settings/filters", a.handlePutFilters)
	mux.HandleFunc("POST /api/filters/preview", a.handlePreviewFilters)
	mux.HandleFunc("GET /api/settings/goals", a.handleGetGoals)
	mux.HandleFunc("PUT /api/settings/goals", a.handlePutGoals)

	mux.HandleFunc("POST /api/ingest", a.handleIngest)
	mux.HandleFunc("GET /api/ingest/known", a.handleKnownIDs)
	mux.HandleFunc("GET /api/parsers/runs", a.handleParserRuns)
	mux.HandleFunc("POST /api/parsers/run", a.handleRunParsers)
	mux.HandleFunc("GET /api/parsers/sources", a.handleParserSources)
	mux.HandleFunc("PUT /api/parsers/sources/{key}", a.handlePutParserSource)

	// Зібраний фронтенд (make build); у розробці його віддає Vite.
	mux.HandleFunc("/", a.serveFrontend)
	return logRequests(mux)
}

func (a *App) serveFrontend(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		http.NotFound(w, r)
		return
	}
	p := filepath.Join(a.cfg.FrontendDist, filepath.Clean("/"+r.URL.Path))
	if st, err := os.Stat(p); err == nil && !st.IsDir() {
		http.ServeFile(w, r, p)
		return
	}
	index := filepath.Join(a.cfg.FrontendDist, "index.html")
	if _, err := os.Stat(index); err != nil {
		http.Error(w, "Фронтенд не зібраний. Запусти `make build` або відкрий Vite dev-сервер (http://localhost:5173).", http.StatusNotFound)
		return
	}
	http.ServeFile(w, r, index)
}

// ---------- JSON-хелпери ----------

func writeJSON(w http.ResponseWriter, v any) { writeJSONStatus(w, http.StatusOK, v) }

func writeJSONStatus(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 20<<20)).Decode(v); err != nil {
		badRequest(w, "invalid JSON: "+err.Error())
		return false
	}
	return true
}

func badRequest(w http.ResponseWriter, msg string) {
	writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": msg})
}

func httpError(w http.ResponseWriter, err error) {
	if err == nil {
		err = errNotFound
	}
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, errNotFound) {
		writeJSONStatus(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	log.Printf("error: %v", err)
	writeJSONStatus(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
}

func logRequests(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		h.ServeHTTP(w, r)
		if strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/api/health" {
			log.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(start).Round(time.Millisecond))
		}
	})
}
