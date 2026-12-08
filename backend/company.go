package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Оцінка компанії: Python-хелпер збирає сторінку компанії й відгуки з DOU,
// агент ставить оцінку 0–10 з коротким висновком. Запускається з черги
// (kind = 'company'), результат кешується в таблиці companies на компанію.

const companiesSchema = `
CREATE TABLE IF NOT EXISTS companies (
	key        TEXT PRIMARY KEY,           -- dou:<slug>
	name       TEXT NOT NULL DEFAULT '',
	url        TEXT NOT NULL DEFAULT '',
	info       TEXT NOT NULL DEFAULT '{}', -- JSON: розмір, офіси, сайт, кількість відгуків
	fetched_at TEXT NOT NULL DEFAULT '',
	score      REAL,                       -- 0–10; NULL — не оцінено (немає відгуків)
	verdict    TEXT NOT NULL DEFAULT '{}', -- JSON: summary, pros, cons, red_flags, confidence
	model      TEXT NOT NULL DEFAULT '',
	rated_at   TEXT NOT NULL DEFAULT ''
);
`

var douCompanyRe = regexp.MustCompile(`jobs\.dou\.ua/companies/([\w.-]+)`)

// companyKey — ключ компанії вакансії; "" — джерело не підтримується.
func companyKey(v *Vacancy) string {
	if m := douCompanyRe.FindStringSubmatch(v.URL); m != nil {
		return "dou:" + strings.ToLower(m[1])
	}
	return ""
}

type companyData struct {
	Name         string `json:"name"`
	URL          string `json:"url"`
	Size         string `json:"size"`
	Offices      string `json:"offices"`
	Site         string `json:"site"`
	About        string `json:"about"`
	ReviewsTotal int    `json:"reviews_total"`
	Reviews      []struct {
		Role           string `json:"role"`
		Date           string `json:"date"`
		Text           string `json:"text"`
		Supports       int    `json:"supports"`
		CompanyReplied bool   `json:"company_replied"`
		Archived       bool   `json:"archived"`
	} `json:"reviews"`
	Error string `json:"error"`
}

type CompanyVerdict struct {
	Summary    string   `json:"summary"`
	Pros       []string `json:"pros"`
	Cons       []string `json:"cons"`
	RedFlags   []string `json:"red_flags"`
	Confidence string   `json:"confidence"` // low | medium | high
}

type Company struct {
	Key       string          `json:"key"`
	Name      string          `json:"name"`
	URL       string          `json:"url"`
	Info      json.RawMessage `json:"info"`
	FetchedAt string          `json:"fetched_at"`
	Score     *float64        `json:"score"`
	Verdict   json.RawMessage `json:"verdict"`
	Model     string          `json:"model"`
	RatedAt   string          `json:"rated_at"`
}

func (a *App) getCompany(key string) (*Company, error) {
	var c Company
	var info, verdict string
	err := a.db.QueryRow(`SELECT key, name, url, info, fetched_at, score, verdict, model, rated_at FROM companies WHERE key = ?`, key).
		Scan(&c.Key, &c.Name, &c.URL, &info, &c.FetchedAt, &c.Score, &verdict, &c.Model, &c.RatedAt)
	if err != nil {
		return nil, err
	}
	c.Info, c.Verdict = json.RawMessage(info), json.RawMessage(verdict)
	return &c, nil
}

func (a *App) fetchCompany(ctx context.Context, key string) (*companyData, error) {
	source, slug, _ := strings.Cut(key, ":")
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, a.cfg.Python, filepath.Join(a.cfg.ParsersDir, "company.py"), source, slug)
	cmd.Dir = a.cfg.ParsersDir
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && len(ee.Stderr) > 0 {
			msg := strings.TrimSpace(string(ee.Stderr))
			if len(msg) > 300 {
				msg = msg[len(msg)-300:]
			}
			return nil, fmt.Errorf("не вдалося завантажити сторінку компанії: %s", msg)
		}
		return nil, fmt.Errorf("не вдалося завантажити сторінку компанії: %w", err)
	}
	var d companyData
	if err := json.Unmarshal(out, &d); err != nil {
		return nil, err
	}
	if d.Error != "" {
		return nil, errors.New(d.Error)
	}
	return &d, nil
}

const defaultCompanyInstructions = `You assess a company as an employer for a software engineer, based only on its DOU.ua page and employee reviews.
Weigh recent reviews more, look for recurring themes, be sceptical of bursts of short glowing reviews, never invent facts.
Few reviews means low confidence and a score near 5-6. Write summary, pros, cons and red flags in Ukrainian.`

func (a *App) companyInstructions() string {
	if b, err := os.ReadFile(filepath.Join(a.cfg.PromptsDir, "company.md")); err == nil && strings.TrimSpace(string(b)) != "" {
		return string(b)
	}
	return defaultCompanyInstructions
}

type rawVerdict struct {
	Key   string   `json:"key"`
	Score *float64 `json:"score"`
	CompanyVerdict
}

// normalize обрізає оцінку до 0–10 з одним знаком і перевіряє впевненість.
func (r rawVerdict) normalize() (float64, CompanyVerdict) {
	s := *r.Score
	if s < 0 {
		s = 0
	}
	if s > 10 {
		s = 10
	}
	switch r.Confidence {
	case "low", "medium", "high":
	default:
		r.Confidence = "medium"
	}
	return float64(int(s*10+0.5)) / 10, r.CompanyVerdict
}

var jsonArrRe = regexp.MustCompile(`(?s)\[.*\]`)
var jsonObjRe = regexp.MustCompile(`(?s)\{.*\}`)

// parseCompanyVerdicts читає JSON-масив оцінок (модель могла обгорнути його в ```json … ```).
// Якщо прийшов один об'єкт замість масиву, приймаємо і його.
func parseCompanyVerdicts(text string) ([]rawVerdict, error) {
	var list []rawVerdict
	if raw := jsonArrRe.FindString(text); raw != "" && json.Unmarshal([]byte(raw), &list) == nil {
		return list, nil
	}
	var one rawVerdict
	if raw := jsonObjRe.FindString(text); raw != "" && json.Unmarshal([]byte(raw), &one) == nil {
		return []rawVerdict{one}, nil
	}
	return nil, fmt.Errorf("модель повернула відповідь не в тому форматі: %.200s", text)
}

// GET /api/vacancies/{id}/company — оцінка компанії вакансії (якщо є).
func (a *App) handleVacancyCompany(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	v, err := a.getVacancy(id)
	if err != nil {
		httpError(w, err)
		return
	}
	key := companyKey(v)
	res := map[string]any{"key": key, "supported": key != "", "company": nil}
	if key != "" {
		if c, err := a.getCompany(key); err == nil {
			res["company"] = c
		}
	}
	writeJSON(w, res)
}

// POST /api/vacancies/{id}/company/rate — поставити оцінку компанії в чергу.
func (a *App) handleRateCompany(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if a.cfg.AIProvider == "" {
		writeJSONStatus(w, http.StatusPreconditionFailed, map[string]string{"error": "Агент вимкнений: додай GEMINI_API_KEY у файл .env і перезапусти бекенд"})
		return
	}
	v, err := a.getVacancy(id)
	if err != nil {
		httpError(w, err)
		return
	}
	key := companyKey(v)
	if key == "" {
		badRequest(w, "Оцінка поки працює лише для компаній з DOU")
		return
	}
	if jobs, err := a.tailorJobs(`j.kind = 'company' AND j.company_key = ? AND j.status IN ('queued', 'running')`, key); err == nil && len(jobs) > 0 {
		writeJSONStatus(w, http.StatusAccepted, jobs[0])
		return
	}
	res, err := a.db.Exec(`INSERT INTO tailor_jobs(vacancy_id, kind, company_key) VALUES(?, 'company', ?)`, id, key)
	if err != nil {
		httpError(w, err)
		return
	}
	jobID, _ := res.LastInsertId()
	a.tailorQ.Wake()
	job, err := a.tailorJob(jobID)
	if err != nil {
		httpError(w, err)
		return
	}
	log.Printf("company: у черзі %s", key)
	writeJSONStatus(w, http.StatusAccepted, job)
}
