package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Scheduler запускає Python-парсери кожні ParseInterval (за замовчуванням 4 години).
type Scheduler struct {
	app     *App
	mu      sync.Mutex
	running bool
	trigger chan runRequest
}

// runRequest — запуск: причина і джерела (порожньо — усі увімкнені).
type runRequest struct {
	why     string
	sources []string
}

func newScheduler(a *App) *Scheduler {
	return &Scheduler{app: a, trigger: make(chan runRequest, 1)}
}

// auto=false (DISABLE_PARSERS=1) — лише ручні запуски з інтерфейсу.
// interruptedMark — початок логу запуску, який обірвався разом із бекендом.
const interruptedMark = "Перервано: бекенд зупинили посеред запуску, результат не записався."

func (s *Scheduler) Start(ctx context.Context, auto bool) {
	// Запуск, що йшов, коли бекенд зупинили, назавжди лишився б «працює»:
	// процес парсера помер разом із бекендом, тож закриваємо такі записи.
	if res, err := s.app.db.Exec(`UPDATE parser_runs SET finished_at = started_at, ok = 0,
			log = ? || CASE WHEN log <> '' THEN char(10) || char(10) || log ELSE '' END
		WHERE finished_at = ''`, interruptedMark); err == nil {
		if n, _ := res.RowsAffected(); n > 0 {
			log.Printf("parser runs: %d interrupted run(s) closed", n)
		}
	}
	go func() {
		// Якщо з останнього запуску минуло більше інтервалу — парсимо одразу після старту.
		if last := s.app.lastRunTime(); auto && (last == "" || olderThan(last, s.app.cfg.ParseInterval)) {
			s.runOnce(ctx, runRequest{why: "startup"})
		}
		t := time.NewTicker(s.app.cfg.ParseInterval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if auto {
					s.runOnce(ctx, runRequest{why: "schedule"})
				}
			case req := <-s.trigger:
				s.runOnce(ctx, req)
			}
		}
	}()
}

func olderThan(ts string, d time.Duration) bool {
	t, err := time.Parse("2006-01-02T15:04:05Z", ts)
	return err != nil || time.Since(t) > d
}

// Trigger — ручний запуск з інтерфейсу (sources порожній — усі увімкнені). false, якщо парсер уже працює.
func (s *Scheduler) Trigger(sources []string) bool {
	s.mu.Lock()
	running := s.running
	s.mu.Unlock()
	if running {
		return false
	}
	select {
	case s.trigger <- runRequest{why: "manual", sources: sources}:
		return true
	default:
		return false
	}
}

func (s *Scheduler) Running() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

func (s *Scheduler) runOnce(ctx context.Context, req runRequest) {
	trigger := req.why
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return
	}
	s.running = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.running = false
		s.mu.Unlock()
	}()

	a := s.app
	sources := req.sources
	if len(sources) == 0 {
		sources = a.enabledSources()
	}
	if len(sources) == 0 {
		log.Printf("parsers: усі джерела вимкнені")
		return
	}
	if len(req.sources) > 0 {
		trigger += ":" + strings.Join(req.sources, ",")
	}
	res, err := a.db.Exec(`INSERT INTO parser_runs(trigger) VALUES(?)`, trigger)
	if err != nil {
		log.Printf("parser run: %v", err)
		return
	}
	runID, _ := res.LastInsertId()
	log.Printf("parsers: start (%s)", trigger)

	runCtx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	args := []string{filepath.Join(a.cfg.ParsersDir, "run.py"), "--api", "http://127.0.0.1:" + a.cfg.Port}
	for _, src := range sources {
		args = append(args, "--source", src)
	}
	cmd := exec.CommandContext(runCtx, a.cfg.Python, args...)
	cmd.Dir = a.cfg.ParsersDir
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	runErr := cmd.Run()

	// Останній рядок виводу run.py — JSON-підсумок {"found": N, "inserted": M}
	var summary struct {
		Found, Inserted int
		Sources         json.RawMessage
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) > 0 {
		_ = json.Unmarshal([]byte(lines[len(lines)-1]), &summary)
	}
	logText := out.String()
	if runErr != nil {
		logText += "\nERROR: " + runErr.Error()
	}
	if len(logText) > 20000 {
		logText = logText[len(logText)-20000:]
	}
	perSource := "{}"
	if len(summary.Sources) > 0 && json.Valid(summary.Sources) {
		perSource = string(summary.Sources)
	}
	a.db.Exec(`UPDATE parser_runs SET finished_at = ?, ok = ?, found = ?, inserted = ?, log = ?, sources = ? WHERE id = ?`,
		nowUTC(), runErr == nil, summary.Found, summary.Inserted, logText, perSource, runID)
	log.Printf("parsers: done ok=%v found=%d inserted=%d", runErr == nil, summary.Found, summary.Inserted)
	// Нові вакансії — нові компанії: оцінюємо їх пакетами у фоні.
	if a.cfg.AutoRateCompanies && ctx.Err() == nil {
		a.enqueueCompanyRatings()
	}
}

// ---------- HTTP ----------

type ParserRun struct {
	ID         int64  `json:"id"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at"`
	Trigger    string `json:"trigger"`
	OK         bool   `json:"ok"`
	Found      int    `json:"found"`
	Inserted   int    `json:"inserted"`
	Log        string `json:"log"`
}

func (a *App) handleParserRuns(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.Query(`SELECT id, started_at, finished_at, trigger, ok, found, inserted, log
		FROM parser_runs ORDER BY id DESC LIMIT 30`)
	if err != nil {
		httpError(w, err)
		return
	}
	defer rows.Close()
	runs := []ParserRun{}
	for rows.Next() {
		var p ParserRun
		if err := rows.Scan(&p.ID, &p.StartedAt, &p.FinishedAt, &p.Trigger, &p.OK, &p.Found, &p.Inserted, &p.Log); err == nil {
			runs = append(runs, p)
		}
	}
	var next string
	if last := a.lastRunTime(); last != "" {
		if t, err := time.Parse("2006-01-02T15:04:05Z", last); err == nil {
			next = t.Add(a.cfg.ParseInterval).Format("2006-01-02T15:04:05Z")
		}
	}
	writeJSON(w, map[string]any{
		"running":  a.sched.Running(),
		"interval": a.cfg.ParseInterval.String(),
		"next_at":  next,
		"runs":     runs,
	})
}

func (a *App) handleRunParsers(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Sources []string `json:"sources"`
	}
	if r.ContentLength > 0 {
		json.NewDecoder(r.Body).Decode(&in)
	}
	known := map[string]bool{}
	for _, s := range a.parserSources() {
		known[s.Key] = true
	}
	for _, s := range in.Sources {
		if !known[s] {
			badRequest(w, "невідоме джерело: "+s)
			return
		}
	}
	if !a.sched.Trigger(in.Sources) {
		writeJSONStatus(w, http.StatusConflict, map[string]string{"error": "парсер уже працює"})
		return
	}
	writeJSONStatus(w, http.StatusAccepted, map[string]bool{"started": true})
}
