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
	trigger chan string
}

func newScheduler(a *App) *Scheduler {
	return &Scheduler{app: a, trigger: make(chan string, 1)}
}

// auto=false (DISABLE_PARSERS=1) — лише ручні запуски з інтерфейсу.
func (s *Scheduler) Start(ctx context.Context, auto bool) {
	go func() {
		// Якщо з останнього запуску минуло більше інтервалу — парсимо одразу після старту.
		if last := s.app.lastRunTime(); auto && (last == "" || olderThan(last, s.app.cfg.ParseInterval)) {
			s.runOnce(ctx, "startup")
		}
		t := time.NewTicker(s.app.cfg.ParseInterval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if auto {
					s.runOnce(ctx, "schedule")
				}
			case why := <-s.trigger:
				s.runOnce(ctx, why)
			}
		}
	}()
}

func olderThan(ts string, d time.Duration) bool {
	t, err := time.Parse("2006-01-02T15:04:05Z", ts)
	return err != nil || time.Since(t) > d
}

// Trigger — ручний запуск з інтерфейсу. false, якщо парсер уже працює.
func (s *Scheduler) Trigger() bool {
	s.mu.Lock()
	running := s.running
	s.mu.Unlock()
	if running {
		return false
	}
	select {
	case s.trigger <- "manual":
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

func (s *Scheduler) runOnce(ctx context.Context, trigger string) {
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
	res, err := a.db.Exec(`INSERT INTO parser_runs(trigger) VALUES(?)`, trigger)
	if err != nil {
		log.Printf("parser run: %v", err)
		return
	}
	runID, _ := res.LastInsertId()
	log.Printf("parsers: start (%s)", trigger)

	runCtx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(runCtx, a.cfg.Python, filepath.Join(a.cfg.ParsersDir, "run.py"),
		"--api", "http://127.0.0.1:"+a.cfg.Port)
	cmd.Dir = a.cfg.ParsersDir
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	runErr := cmd.Run()

	// Останній рядок виводу run.py — JSON-підсумок {"found": N, "inserted": M}
	var summary struct{ Found, Inserted int }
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
	a.db.Exec(`UPDATE parser_runs SET finished_at = ?, ok = ?, found = ?, inserted = ?, log = ? WHERE id = ?`,
		nowUTC(), runErr == nil, summary.Found, summary.Inserted, logText, runID)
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
	if !a.sched.Trigger() {
		writeJSONStatus(w, http.StatusConflict, map[string]string{"error": "парсер уже працює"})
		return
	}
	writeJSONStatus(w, http.StatusAccepted, map[string]bool{"started": true})
}
