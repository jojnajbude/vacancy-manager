package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Черга адаптацій: кнопка «Адаптувати» лише ставить вакансію в чергу й одразу
// повертається, а воркер у фоні по одній пише CV і листи. Черга живе в базі,
// тож переживає перезавантаження сторінки й перезапуск бекенду.
// Задачі, що чекають, воркер збирає в пакет і виконує одним запитом до моделі:
// у безкоштовного Gemini мало запитів на день, але великий контекст.

const tailorJobsSchema = `
CREATE TABLE IF NOT EXISTS tailor_jobs (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	vacancy_id  INTEGER NOT NULL REFERENCES vacancies(id) ON DELETE CASCADE,
	status      TEXT NOT NULL DEFAULT 'queued', -- queued | running | done | error
	error       TEXT NOT NULL DEFAULT '',
	model       TEXT NOT NULL DEFAULT '',
	cv_id       INTEGER,
	letter_id   INTEGER,
	created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
	started_at  TEXT NOT NULL DEFAULT '',
	finished_at TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS tailor_jobs_status ON tailor_jobs(status);
`

type TailorJob struct {
	ID         int64  `json:"id"`
	Kind       string `json:"kind"`        // tailor — CV і лист; company — оцінка компанії
	CompanyKey string `json:"company_key"` // для kind = company
	VacancyID  int64  `json:"vacancy_id"`
	Status     string `json:"status"`
	Error      string `json:"error"`
	Model      string `json:"model"`
	CVID       *int64 `json:"cv_id"`
	LetterID   *int64 `json:"letter_id"`
	CreatedAt  string `json:"created_at"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at"`
	Dismissed  bool   `json:"dismissed"` // прибрана зі сповіщень «Агента», лишається в історії
	Title      string `json:"title"`
	Company    string `json:"company"`
}

type TailorQueue struct {
	app    *App
	wake   chan struct{}
	mu     sync.Mutex
	cur    map[int64]bool     // id задач поточного пакета
	killed map[int64]bool     // скасовані з інтерфейсу задачі цього пакета
	cancel context.CancelFunc // скасувати поточний пакет
}

func newTailorQueue(a *App) *TailorQueue {
	return &TailorQueue{app: a, wake: make(chan struct{}, 1)}
}

func (q *TailorQueue) Start(ctx context.Context) error {
	if _, err := q.app.db.Exec(tailorJobsSchema + companiesSchema); err != nil {
		return err
	}
	// Черга з'явилась раніше за оцінку компаній — додаємо колонки в наявну таблицю.
	for _, col := range []string{`kind TEXT NOT NULL DEFAULT 'tailor'`, `company_key TEXT NOT NULL DEFAULT ''`, `dismissed INTEGER NOT NULL DEFAULT 0`} {
		if _, err := q.app.db.Exec(`ALTER TABLE tailor_jobs ADD COLUMN ` + col); err != nil && !strings.Contains(err.Error(), "duplicate column") {
			return err
		}
	}
	// Бекенд зупинили посеред адаптації — повертаємо задачу в чергу.
	q.app.db.Exec(`UPDATE tailor_jobs SET status = 'queued', started_at = '' WHERE status = 'running'`)
	go func() {
		for {
			for q.runNext(ctx) {
			}
			select {
			case <-ctx.Done():
				return
			case <-q.wake:
			case <-time.After(time.Minute):
			}
		}
	}()
	q.Wake()
	return nil
}

func (q *TailorQueue) Wake() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// queuedJob — задача з черги, що потрапила в пакет.
type queuedJob struct {
	ID, VacancyID int64
	CompanyKey    string
}

// runNext бере найстарішу задачу з черги разом з іншими задачами того ж типу,
// що чекають (до TAILOR_BATCH_SIZE або COMPANY_BATCH_SIZE), і виконує їх одним
// запитом до моделі. false — черга порожня.
func (q *TailorQueue) runNext(ctx context.Context) bool {
	a := q.app
	db := a.db
	var kind string
	err := db.QueryRow(`SELECT kind FROM tailor_jobs WHERE status = 'queued' ORDER BY id LIMIT 1`).Scan(&kind)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			log.Printf("tailor queue: %v", err)
		}
		return false
	}
	limit := a.cfg.TailorBatch
	if kind == "company" {
		limit = a.cfg.CompanyBatch
	}
	jobs, err := q.takeBatch(kind, limit)
	if err != nil || len(jobs) == 0 {
		if err != nil {
			log.Printf("tailor queue: %v", err)
		}
		return false
	}

	// Пакет довший — даємо більше часу (CV з листом пишеться ~20–40 с, сторінка компанії з відгуками — до хвилини).
	timeout := min(25*time.Minute, 6*time.Minute+time.Duration(len(jobs)-1)*90*time.Second)
	jobCtx, cancel := context.WithTimeout(ctx, timeout)
	ids := map[int64]bool{}
	for _, j := range jobs {
		ids[j.ID] = true
	}
	q.mu.Lock()
	q.cur, q.killed, q.cancel = ids, map[int64]bool{}, cancel
	q.mu.Unlock()

	// Результат кожної задачі: помилка або моделі й документи.
	type outcome struct {
		err      error
		model    string
		cv, lett int64
	}
	results := map[int64]outcome{}
	if kind == "company" {
		keys := []string{}
		seen := map[string]bool{}
		for _, j := range jobs {
			if !seen[j.CompanyKey] {
				seen[j.CompanyKey] = true
				keys = append(keys, j.CompanyKey)
			}
		}
		failed, model, err := a.rateCompanies(jobCtx, keys)
		for _, j := range jobs {
			e := err
			if e == nil {
				e = failed[j.CompanyKey]
			}
			results[j.ID] = outcome{err: e, model: model}
		}
	} else {
		vids := []int64{}
		seen := map[int64]bool{}
		for _, j := range jobs {
			if !seen[j.VacancyID] {
				seen[j.VacancyID] = true
				vids = append(vids, j.VacancyID)
			}
		}
		if len(vids) > 1 {
			log.Printf("tailor queue: пакет із %d вакансій одним запитом", len(vids))
		}
		done, failed, model, err := a.tailorBatch(jobCtx, vids)
		for _, j := range jobs {
			switch {
			case err != nil:
				results[j.ID] = outcome{err: err}
			case failed[j.VacancyID] != nil:
				results[j.ID] = outcome{err: failed[j.VacancyID]}
			default:
				d := done[j.VacancyID]
				results[j.ID] = outcome{model: model, cv: d[0], lett: d[1]}
			}
		}
	}
	cancel()
	q.mu.Lock()
	killed := q.killed
	q.cur, q.killed, q.cancel = nil, nil, nil
	q.mu.Unlock()

	if ctx.Err() != nil { // бекенд зупиняється — задачі лишаться «running» і повернуться в чергу при старті
		return false
	}
	for _, j := range jobs {
		r := results[j.ID]
		switch {
		case killed[j.ID]: // скасовано з інтерфейсу; якщо модель встигла відповісти, документи лишаються
			db.Exec(`DELETE FROM tailor_jobs WHERE id = ?`, j.ID)
		case r.err != nil:
			log.Printf("tailor queue: задача %d (вакансія %d): %v", j.ID, j.VacancyID, r.err)
			db.Exec(`UPDATE tailor_jobs SET status = 'error', error = ?, finished_at = ? WHERE id = ?`, r.err.Error(), nowUTC(), j.ID)
		default:
			var cv, letter any
			if r.cv > 0 {
				cv = r.cv
			}
			if r.lett > 0 {
				letter = r.lett
			}
			db.Exec(`UPDATE tailor_jobs SET status = 'done', error = '', model = ?, cv_id = ?, letter_id = ?, finished_at = ? WHERE id = ?`,
				r.model, cv, letter, nowUTC(), j.ID)
		}
	}
	return true
}

// takeBatch позначає як «running» до limit найстаріших задач цього типу.
func (q *TailorQueue) takeBatch(kind string, limit int) ([]queuedJob, error) {
	db := q.app.db
	rows, err := db.Query(`SELECT id, vacancy_id, company_key FROM tailor_jobs WHERE status = 'queued' AND kind = ? ORDER BY id LIMIT ?`, kind, limit)
	if err != nil {
		return nil, err
	}
	var jobs []queuedJob
	for rows.Next() {
		var j queuedJob
		if err := rows.Scan(&j.ID, &j.VacancyID, &j.CompanyKey); err != nil {
			rows.Close()
			return nil, err
		}
		jobs = append(jobs, j)
	}
	rows.Close()
	now := nowUTC()
	for _, j := range jobs {
		if _, err := db.Exec(`UPDATE tailor_jobs SET status = 'running', started_at = ? WHERE id = ?`, now, j.ID); err != nil {
			return nil, err
		}
	}
	return jobs, nil
}

func (a *App) tailorJob(id int64) (TailorJob, error) {
	jobs, err := a.tailorJobs(`j.id = ?`, id)
	if err != nil {
		return TailorJob{}, err
	}
	if len(jobs) == 0 {
		return TailorJob{}, errNotFound
	}
	return jobs[0], nil
}

func (a *App) tailorJobs(where string, args ...any) ([]TailorJob, error) {
	rows, err := a.db.Query(`SELECT j.id, j.kind, j.company_key, j.vacancy_id, j.status, j.error, j.model, j.cv_id, j.letter_id,
		j.created_at, j.started_at, j.finished_at, j.dismissed, v.title, v.company
		FROM tailor_jobs j JOIN vacancies v ON v.id = j.vacancy_id WHERE `+where+` ORDER BY j.id DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TailorJob{}
	for rows.Next() {
		var j TailorJob
		if err := rows.Scan(&j.ID, &j.Kind, &j.CompanyKey, &j.VacancyID, &j.Status, &j.Error, &j.Model, &j.CVID, &j.LetterID,
			&j.CreatedAt, &j.StartedAt, &j.FinishedAt, &j.Dismissed, &j.Title, &j.Company); err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// POST /api/vacancies/{id}/tailor — поставити вакансію в чергу адаптації.
func (a *App) handleTailor(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if msg := a.tailorPrecheck(); msg != "" {
		writeJSONStatus(w, http.StatusPreconditionFailed, map[string]string{"error": msg})
		return
	}
	if _, err := a.getVacancy(id); err != nil {
		httpError(w, err)
		return
	}
	// Вакансія вже в черзі — не дублюємо.
	if jobs, err := a.tailorJobs(`j.kind = 'tailor' AND j.vacancy_id = ? AND j.status IN ('queued', 'running')`, id); err == nil && len(jobs) > 0 {
		writeJSONStatus(w, http.StatusAccepted, jobs[0])
		return
	}
	res, err := a.db.Exec(`INSERT INTO tailor_jobs(vacancy_id) VALUES(?)`, id)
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
	writeJSONStatus(w, http.StatusAccepted, job)
}

// POST /api/tailor/batch {vacancy_ids} — поставити в чергу кілька вакансій.
// Воркер виконає їх одним запитом до моделі (до TAILOR_BATCH_SIZE за раз).
func (a *App) handleTailorBatch(w http.ResponseWriter, r *http.Request) {
	var in struct {
		VacancyIDs []int64 `json:"vacancy_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || len(in.VacancyIDs) == 0 {
		badRequest(w, "потрібен список vacancy_ids")
		return
	}
	if msg := a.tailorPrecheck(); msg != "" {
		writeJSONStatus(w, http.StatusPreconditionFailed, map[string]string{"error": msg})
		return
	}
	var ids []int64
	for _, id := range in.VacancyIDs {
		if _, err := a.getVacancy(id); err != nil {
			continue
		}
		if jobs, err := a.tailorJobs(`j.kind = 'tailor' AND j.vacancy_id = ? AND j.status IN ('queued', 'running')`, id); err == nil && len(jobs) > 0 {
			continue
		}
		ids = append(ids, id)
	}
	// Однією транзакцією, щоб воркер побачив увесь пакет одразу.
	added := 0
	if len(ids) > 0 {
		tx, err := a.db.Begin()
		if err != nil {
			httpError(w, err)
			return
		}
		for _, id := range ids {
			if _, err := tx.Exec(`INSERT INTO tailor_jobs(vacancy_id) VALUES(?)`, id); err == nil {
				added++
			}
		}
		if err := tx.Commit(); err != nil {
			httpError(w, err)
			return
		}
	}
	a.tailorQ.Wake()
	requests := (added + a.cfg.TailorBatch - 1) / a.cfg.TailorBatch
	writeJSONStatus(w, http.StatusAccepted, map[string]int{"queued": added, "requests": requests, "batch_size": a.cfg.TailorBatch})
}

// POST /api/companies/rate-new — оцінити ще не оцінені компанії свіжих вакансій.
func (a *App) handleRateNewCompanies(w http.ResponseWriter, r *http.Request) {
	if a.ai().AIProvider == "" {
		writeJSONStatus(w, http.StatusPreconditionFailed, map[string]string{"error": "Агент вимкнений: додай ключ Gemini або Claude на сторінці «Налаштування»"})
		return
	}
	writeJSONStatus(w, http.StatusAccepted, map[string]int{"queued": a.enqueueCompanyRatings(), "batch_size": a.cfg.CompanyBatch})
}

// GET /api/tailor/jobs — активні задачі й завершені за останню добу.
func (a *App) handleTailorJobs(w http.ResponseWriter, r *http.Request) {
	since := time.Now().UTC().Add(-24 * time.Hour).Format("2006-01-02T15:04:05Z")
	jobs, err := a.tailorJobs(`j.status IN ('queued', 'running') OR (j.finished_at >= ? AND j.dismissed = 0)`, since)
	if err != nil {
		httpError(w, err)
		return
	}
	writeJSON(w, jobs)
}

// POST /api/tailor/jobs/{id}/retry — повторити задачу з помилкою.
func (a *App) handleTailorRetry(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	res, err := a.db.Exec(`UPDATE tailor_jobs SET status = 'queued', error = '', started_at = '', finished_at = '', dismissed = 0
		WHERE id = ? AND status = 'error'`, id)
	if err != nil {
		httpError(w, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		badRequest(w, "повторити можна лише задачу з помилкою")
		return
	}
	a.tailorQ.Wake()
	job, err := a.tailorJob(id)
	if err != nil {
		httpError(w, err)
		return
	}
	writeJSON(w, job)
}

// DELETE /api/tailor/jobs/{id} — скасувати задачу або прибрати її зі списку.
// Готові документи лишаються.
func (a *App) handleTailorDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	q := a.tailorQ
	q.mu.Lock()
	if q.cur[id] && q.cancel != nil {
		// Задача в поточному пакеті: воркер сам її видалить. Запит до моделі
		// зупиняємо, лише коли скасовано весь пакет — інакше решта задач пропаде.
		q.killed[id] = true
		if len(q.killed) == len(q.cur) {
			q.cancel()
		}
		q.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
		return
	}
	q.mu.Unlock()
	if _, err := a.db.Exec(`DELETE FROM tailor_jobs WHERE id = ? AND status != 'running'`, id); err != nil {
		httpError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// POST /api/tailor/jobs/dismiss — прибрати зі сповіщень «Агента» всі готові й невдалі задачі.
// Задачі лишаються в історії; ті, що в черзі й у роботі, не зачіпаються.
func (a *App) handleTailorDismissAll(w http.ResponseWriter, r *http.Request) {
	res, err := a.db.Exec(`UPDATE tailor_jobs SET dismissed = 1 WHERE status IN ('done', 'error') AND dismissed = 0`)
	if err != nil {
		httpError(w, err)
		return
	}
	n, _ := res.RowsAffected()
	writeJSON(w, map[string]int64{"dismissed": n})
}

// POST /api/tailor/jobs/{id}/dismiss — прибрати одну готову задачу зі сповіщень.
func (a *App) handleTailorDismiss(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if _, err := a.db.Exec(`UPDATE tailor_jobs SET dismissed = 1 WHERE id = ? AND status IN ('done', 'error')`, id); err != nil {
		httpError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GET /api/tailor/history — усі задачі агента (зокрема прибрані зі сповіщень), найновіші спершу.
func (a *App) handleTailorHistory(w http.ResponseWriter, r *http.Request) {
	jobs, err := a.tailorJobs(`1 = 1`)
	if err != nil {
		httpError(w, err)
		return
	}
	writeJSON(w, jobs)
}
