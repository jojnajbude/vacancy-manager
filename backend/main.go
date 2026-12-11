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
	GeminiFallback []string         // запасні моделі Gemini, по черзі
	Custom         []CustomProvider // свої OpenAI-сумісні провайдери (OpenRouter тощо)
	CVOrder        []ChainItem      // провайдери для CV і персональних даних, за пріоритетом
	CompanyOrder   []ChainItem      // провайдери для оцінки компаній (лише публічні дані)
	AIProvider     string           // перший робочий з CVOrder (або AI_PROVIDER з .env); "" — агент CV вимкнений
	AIProviderEnv  string           // AI_PROVIDER з .env як є (для перенесення в базу)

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

// withProvider обирає, хто пише CV першим: перший увімкнений робочий провайдер у cvOrder().
// AI_PROVIDER з .env (чи старе поле provider у базі) ставить свого провайдера на початок.
// Без ключа агент CV вимкнений.
func (c Config) withProvider() Config {
	if c.AIProvider == "claude" {
		c.AIProvider = "anthropic"
	}
	if c.AIProvider != "" {
		c.CVOrder = append([]ChainItem{{c.AIProvider, true}}, c.CVOrder...)
	}
	c.AIProvider = ""
	for _, it := range c.cvOrder() {
		if it.On && c.usable(it.ID) {
			c.AIProvider = it.ID
			break
		}
	}
	return c
}

type aiStep struct{ Provider, Model string } // Provider: gemini | anthropic | custom:<id>

// ChainItem — провайдер у списку пріоритету задачі; On — чи можна йому цю задачу.
type ChainItem struct {
	ID string `json:"id"` // gemini | anthropic | custom:<id>
	On bool   `json:"on"`
}

// cvOrder і companyOrder — провайдери задачі за пріоритетом з адмінки.
// CV — персональні дані, тож свої провайдери (OpenRouter тощо) туди за замовчуванням не йдуть.
func (c Config) cvOrder() []ChainItem      { return c.order(c.CVOrder, true) }
func (c Config) companyOrder() []ChainItem { return c.order(c.CompanyOrder, false) }

// order — збережений список без видалених провайдерів, плюс ті, яких у ньому ще немає,
// у стандартному порядку: Gemini, свої, Claude (платний — останній); якщо Claude
// у списку останній, нові стають перед ним.
func (c Config) order(saved []ChainItem, personal bool) []ChainItem {
	all := []string{"gemini"}
	for _, p := range c.Custom {
		all = append(all, "custom:"+p.ID)
	}
	all = append(all, "anthropic")
	known := map[string]bool{}
	for _, g := range all {
		known[g] = true
	}
	var out []ChainItem
	seen := map[string]bool{}
	for _, it := range saved {
		if known[it.ID] && !seen[it.ID] {
			seen[it.ID] = true
			out = append(out, it)
		}
	}
	var tail []ChainItem
	if n := len(out); n > 1 && out[n-1].ID == "anthropic" {
		out, tail = out[:n-1], out[n-1:]
	}
	for _, g := range all {
		if !seen[g] {
			out = append(out, ChainItem{g, !personal || !strings.HasPrefix(g, "custom:")})
		}
	}
	return append(out, tail...)
}

func (c Config) custom(group string) *CustomProvider {
	id, ok := strings.CutPrefix(group, "custom:")
	if !ok {
		return nil
	}
	for i := range c.Custom {
		if c.Custom[i].ID == id {
			return &c.Custom[i]
		}
	}
	return nil
}

// usable — чи можна звертатися до провайдера: є ключ (у свого — адреса й модель; ключ
// необов'язковий, бо локальному серверу він не потрібен).
func (c Config) usable(group string) bool {
	switch group {
	case "gemini":
		return c.GeminiKey != ""
	case "anthropic":
		return c.AnthropicKey != ""
	}
	p := c.custom(group)
	return p != nil && p.BaseURL != "" && len(p.Models) > 0
}

// steps — моделі одного провайдера по черзі; company — для оцінки компаній.
func (c Config) steps(group string, company bool) []aiStep {
	if !c.usable(group) {
		return nil
	}
	var models []string
	switch group {
	case "gemini":
		models = append([]string{c.GeminiModel}, c.GeminiFallback...)
		if company {
			models = append([]string{c.CompanyModel}, c.CompanyFallback...)
		}
	case "anthropic":
		models = []string{c.AnthropicModel}
	default:
		p := c.custom(group)
		models = p.Models
		if company && len(p.CompanyModels) > 0 {
			models = p.CompanyModels
		}
	}
	var steps []aiStep
	seen := map[string]bool{}
	for _, m := range models {
		if !seen[m] {
			seen[m] = true
			steps = append(steps, aiStep{group, m})
		}
	}
	return steps
}

// chain — моделі увімкнених провайдерів за пріоритетом, у кожного його моделі по черзі
// (у кожної моделі Gemini і безкоштовних моделей свій ліміт). lite — дешевші моделі
// (COMPANY_MODEL у Gemini, «для оцінки компаній» у своїх).
func (c Config) chain(items []ChainItem, lite bool) []aiStep {
	var steps []aiStep
	for _, it := range items {
		if it.On {
			steps = append(steps, c.steps(it.ID, lite)...)
		}
	}
	return steps
}

// aiChain — моделі для CV.
func (c Config) aiChain() []aiStep { return c.chain(c.cvOrder(), false) }

// cvLiteChain — для простих задач з CV (розбір у форму): ті самі провайдери, що й для CV,
// бо це персональні дані, але дешевші моделі, щоб не витрачати ліміт моделей CV.
func (c Config) cvLiteChain() []aiStep { return c.chain(c.cvOrder(), true) }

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

// companyChain — моделі для оцінки компаній (лише публічні дані DOU): свої провайдери
// й дешевші моделі, щоб не витрачати ліміт моделей CV.
func (c Config) companyChain() []aiStep { return c.chain(c.companyOrder(), true) }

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

// aiModel — назва основної моделі (для інтерфейсу й логів).
func (c Config) aiModel() string {
	if ch := c.aiChain(); len(ch) > 0 {
		return ch[0].Model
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
	mux.HandleFunc("POST /api/vacancies/{id}/recruiters/find", a.handleFindRecruiters)
	mux.HandleFunc("POST /api/vacancies/{id}/followup", a.handleWriteFollowup)
	mux.HandleFunc("PUT /api/vacancies/{id}/followup", a.handleSaveFollowup)
	mux.HandleFunc("POST /api/followup/batch", a.handleFollowupBatch)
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
