package main

import (
	"database/sql"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ---------- Контакти рекрутерів ----------

type Contact struct {
	ID        int64  `json:"id"`
	VacancyID int64  `json:"vacancy_id"`
	Name      string `json:"name"`
	Role      string `json:"role"`
	Email     string `json:"email"`
	Telegram  string `json:"telegram"`
	LinkedIn  string `json:"linkedin"`
	Phone     string `json:"phone"`
	Notes     string `json:"notes"`
}

func (a *App) listContacts(vacancyID int64) ([]Contact, error) {
	rows, err := a.db.Query(`SELECT id, vacancy_id, name, role, email, telegram, linkedin, phone, notes
		FROM contacts WHERE vacancy_id = ? ORDER BY id`, vacancyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Contact{}
	for rows.Next() {
		var c Contact
		if err := rows.Scan(&c.ID, &c.VacancyID, &c.Name, &c.Role, &c.Email, &c.Telegram, &c.LinkedIn, &c.Phone, &c.Notes); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (a *App) handleCreateContact(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var c Contact
	if !readJSON(w, r, &c) {
		return
	}
	res, err := a.db.Exec(`INSERT INTO contacts(vacancy_id, name, role, email, telegram, linkedin, phone, notes)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?)`, id, c.Name, c.Role, c.Email, c.Telegram, c.LinkedIn, c.Phone, c.Notes)
	if err != nil {
		httpError(w, err)
		return
	}
	c.ID, _ = res.LastInsertId()
	c.VacancyID = id
	writeJSONStatus(w, http.StatusCreated, c)
}

func (a *App) handleUpdateContact(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var c Contact
	if !readJSON(w, r, &c) {
		return
	}
	_, err := a.db.Exec(`UPDATE contacts SET name=?, role=?, email=?, telegram=?, linkedin=?, phone=?, notes=? WHERE id=?`,
		c.Name, c.Role, c.Email, c.Telegram, c.LinkedIn, c.Phone, c.Notes, id)
	if err != nil {
		httpError(w, err)
		return
	}
	c.ID = id
	writeJSON(w, c)
}

func (a *App) handleDeleteContact(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if _, err := a.db.Exec(`DELETE FROM contacts WHERE id = ?`, id); err != nil {
		httpError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- Документи: CV і супровідні листи ----------

type Document struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	Filename  string `json:"filename"`
	Mime      string `json:"mime"`
	Content   string `json:"content"`
	Original  bool   `json:"original"`
	VacancyID *int64 `json:"vacancy_id"`
	CreatedAt string `json:"created_at"`
	HasFile   bool   `json:"has_file"`
	// Checks: що перевірити в адаптованому CV (див. cv_check.go); рахується на льоту.
	Checks []string `json:"checks,omitempty"`
}

func (a *App) listDocuments(where string, args ...any) ([]Document, error) {
	rows, err := a.db.Query(`SELECT id, kind, title, filename, mime, content, original, vacancy_id, created_at
		FROM documents WHERE `+where+` ORDER BY original DESC, id DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Document{}
	for rows.Next() {
		var d Document
		var vid sql.NullInt64
		if err := rows.Scan(&d.ID, &d.Kind, &d.Title, &d.Filename, &d.Mime, &d.Content, &d.Original, &vid, &d.CreatedAt); err != nil {
			return nil, err
		}
		if vid.Valid {
			d.VacancyID = &vid.Int64
		}
		d.HasFile = d.Filename != ""
		out = append(out, d)
	}
	return out, rows.Err()
}

// GET /api/documents?kind=cv&scope=general|all
func (a *App) handleListDocuments(w http.ResponseWriter, r *http.Request) {
	where := []string{"1 = 1"}
	args := []any{}
	if k := r.URL.Query().Get("kind"); k != "" {
		where = append(where, "kind = ?")
		args = append(args, k)
	}
	if r.URL.Query().Get("scope") == "general" {
		where = append(where, "vacancy_id IS NULL")
	}
	docs, err := a.listDocuments(strings.Join(where, " AND "), args...)
	if err != nil {
		httpError(w, err)
		return
	}
	writeJSON(w, docs)
}

// POST /api/documents — multipart: kind, title, content, original, vacancy_id, file (необов'язково).
func (a *App) handleCreateDocument(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		badRequest(w, "expected multipart form")
		return
	}
	kind := r.FormValue("kind")
	if kind != "cv" && kind != "cover_letter" {
		badRequest(w, "kind must be cv or cover_letter")
		return
	}
	title := strings.TrimSpace(r.FormValue("title"))
	content := r.FormValue("content")
	original := r.FormValue("original") == "true" || r.FormValue("original") == "1"
	var vacancyID any
	if s := r.FormValue("vacancy_id"); s != "" {
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			vacancyID = n
		}
	}

	filename, mimeType := "", ""
	if f, hdr, err := r.FormFile("file"); err == nil {
		defer f.Close()
		ext := strings.ToLower(filepath.Ext(hdr.Filename))
		filename = fmt.Sprintf("%d%s", time.Now().UnixNano(), ext)
		dst, err := os.Create(filepath.Join(a.cfg.DataDir, "uploads", filename))
		if err != nil {
			httpError(w, err)
			return
		}
		if _, err := io.Copy(dst, f); err != nil {
			dst.Close()
			httpError(w, err)
			return
		}
		dst.Close()
		mimeType = hdr.Header.Get("Content-Type")
		if mimeType == "" {
			mimeType = mime.TypeByExtension(ext)
		}
		if title == "" {
			title = hdr.Filename
		}
		if strings.TrimSpace(content) == "" {
			content = a.extractText(filepath.Join(a.cfg.DataDir, "uploads", filename))
		}
	}
	if title == "" {
		title = map[string]string{"cv": "CV", "cover_letter": "Супровідний лист"}[kind]
	}
	if original {
		// Оригінальне CV лише одне
		a.db.Exec(`UPDATE documents SET original = 0 WHERE kind = ?`, kind)
	}
	res, err := a.db.Exec(`INSERT INTO documents(kind, title, filename, mime, content, original, vacancy_id) VALUES(?, ?, ?, ?, ?, ?, ?)`,
		kind, title, filename, mimeType, content, original, vacancyID)
	if err != nil {
		httpError(w, err)
		return
	}
	id, _ := res.LastInsertId()
	docs, err := a.listDocuments(`id = ?`, id)
	if err != nil || len(docs) == 0 {
		httpError(w, err)
		return
	}
	writeJSONStatus(w, http.StatusCreated, docs[0])
}

// extractText дістає текст із PDF/DOCX через Python-хелпер (для агента адаптації).
func (a *App) extractText(path string) string {
	script := filepath.Join(a.cfg.ParsersDir, "extract_text.py")
	if _, err := os.Stat(script); err != nil {
		return ""
	}
	out, err := exec.Command(a.cfg.Python, script, path).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func (a *App) handleUpdateDocument(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Title    *string `json:"title"`
		Content  *string `json:"content"`
		Original *bool   `json:"original"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Title != nil {
		a.db.Exec(`UPDATE documents SET title = ? WHERE id = ?`, *in.Title, id)
	}
	if in.Content != nil {
		a.db.Exec(`UPDATE documents SET content = ? WHERE id = ?`, *in.Content, id)
	}
	if in.Original != nil {
		if *in.Original {
			a.db.Exec(`UPDATE documents SET original = 0 WHERE kind = (SELECT kind FROM documents WHERE id = ?)`, id)
		}
		a.db.Exec(`UPDATE documents SET original = ? WHERE id = ?`, *in.Original, id)
	}
	docs, err := a.listDocuments(`id = ?`, id)
	if err != nil || len(docs) == 0 {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, docs[0])
}

func (a *App) handleDeleteDocument(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var filename string
	a.db.QueryRow(`SELECT filename FROM documents WHERE id = ?`, id).Scan(&filename)
	if _, err := a.db.Exec(`DELETE FROM documents WHERE id = ?`, id); err != nil {
		httpError(w, err)
		return
	}
	if filename != "" {
		os.Remove(filepath.Join(a.cfg.DataDir, "uploads", filename))
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) handleDocumentFile(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var filename, title, mimeType string
	if err := a.db.QueryRow(`SELECT filename, title, mime FROM documents WHERE id = ?`, id).Scan(&filename, &title, &mimeType); err != nil || filename == "" {
		http.NotFound(w, r)
		return
	}
	if mimeType != "" {
		w.Header().Set("Content-Type", mimeType)
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": title}))
	http.ServeFile(w, r, filepath.Join(a.cfg.DataDir, "uploads", filepath.Base(filename)))
}

// ---------- Завдання ----------

type Task struct {
	ID        int64  `json:"id"`
	Title     string `json:"title"`
	DueDate   string `json:"due_date"`
	Done      bool   `json:"done"`
	VacancyID *int64 `json:"vacancy_id"`
	Company   string `json:"company,omitempty"`
}

// GET /api/tasks?date=YYYY-MM-DD — завдання на дату + прострочені невиконані.
func (a *App) handleListTasks(w http.ResponseWriter, r *http.Request) {
	date := r.URL.Query().Get("date")
	if date == "" {
		date = time.Now().Format("2006-01-02")
	}
	rows, err := a.db.Query(`SELECT t.id, t.title, t.due_date, t.done, t.vacancy_id, COALESCE(v.company, '')
		FROM tasks t LEFT JOIN vacancies v ON v.id = t.vacancy_id
		WHERE t.due_date = ? OR (t.done = 0 AND t.due_date <> '' AND t.due_date < ?)
		ORDER BY t.done, t.due_date, t.id`, date, date)
	if err != nil {
		httpError(w, err)
		return
	}
	defer rows.Close()
	out := []Task{}
	for rows.Next() {
		var t Task
		var vid sql.NullInt64
		if err := rows.Scan(&t.ID, &t.Title, &t.DueDate, &t.Done, &vid, &t.Company); err != nil {
			httpError(w, err)
			return
		}
		if vid.Valid {
			t.VacancyID = &vid.Int64
		}
		out = append(out, t)
	}
	writeJSON(w, out)
}

func (a *App) handleCreateTask(w http.ResponseWriter, r *http.Request) {
	var t Task
	if !readJSON(w, r, &t) {
		return
	}
	if strings.TrimSpace(t.Title) == "" {
		badRequest(w, "title is required")
		return
	}
	if t.DueDate == "" {
		t.DueDate = time.Now().Format("2006-01-02")
	}
	res, err := a.db.Exec(`INSERT INTO tasks(title, due_date, vacancy_id) VALUES(?, ?, ?)`, t.Title, t.DueDate, t.VacancyID)
	if err != nil {
		httpError(w, err)
		return
	}
	t.ID, _ = res.LastInsertId()
	writeJSONStatus(w, http.StatusCreated, t)
}

func (a *App) handleUpdateTask(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Title   *string `json:"title"`
		DueDate *string `json:"due_date"`
		Done    *bool   `json:"done"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Title != nil {
		a.db.Exec(`UPDATE tasks SET title = ? WHERE id = ?`, *in.Title, id)
	}
	if in.DueDate != nil {
		a.db.Exec(`UPDATE tasks SET due_date = ? WHERE id = ?`, *in.DueDate, id)
	}
	if in.Done != nil {
		a.db.Exec(`UPDATE tasks SET done = ? WHERE id = ?`, *in.Done, id)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) handleDeleteTask(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	a.db.Exec(`DELETE FROM tasks WHERE id = ?`, id)
	w.WriteHeader(http.StatusNoContent)
}

// ---------- Статистика ----------

func (a *App) handleStats(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).UTC().Format("2006-01-02T15:04:05Z")
	count := func(q string, args ...any) int {
		var n int
		a.db.QueryRow(q, args...).Scan(&n)
		return n
	}
	byStatus := map[string]int{}
	rows, err := a.db.Query(`SELECT status, COUNT(*) FROM vacancies GROUP BY status`)
	if err == nil {
		for rows.Next() {
			var s string
			var n int
			if rows.Scan(&s, &n) == nil {
				byStatus[s] = n
			}
		}
		rows.Close()
	}
	newCount := 0
	if list, err := a.newMatching(getSetting(a.db, "filters", defaultFilters())); err == nil {
		newCount = len(list)
	}
	goals := getSetting(a.db, "goals", defaultGoals())
	writeJSON(w, map[string]any{
		"today": map[string]int{
			"applications":      count(`SELECT COUNT(DISTINCT vacancy_id) FROM status_history WHERE to_status = 'applied' AND at >= ?`, startOfDay),
			"followups":         count(`SELECT COUNT(DISTINCT vacancy_id) FROM status_history WHERE to_status = 'followup' AND at >= ?`, startOfDay),
			"applications_goal": goals.DailyApplications,
			"followups_goal":    goals.DailyFollowups,
		},
		// «Загальний прогрес»: скільки зараз на кожній стадії
		"by_status":      byStatus,
		"new_matching":   newCount,
		"total_found":    count(`SELECT COUNT(*) FROM vacancies WHERE manual = 0`),
		"last_parser_at": a.lastRunTime(),
	})
}

func (a *App) lastRunTime() string {
	var s string
	a.db.QueryRow(`SELECT finished_at FROM parser_runs WHERE finished_at <> '' ORDER BY id DESC LIMIT 1`).Scan(&s)
	return s
}
