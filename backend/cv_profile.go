package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Структурований профіль CV: форма на сторінці «Мої CV». Профіль зберігається в
// settings (ключ cv_profile), а текст оригінального CV, з яким працює агент,
// фронтенд генерує з нього (Markdown у тій самій структурі, що й адаптовані CV).

const cvProfileKey = "cv_profile"

// GET /api/cv/profile → {profile: {...} | null}
func (a *App) handleGetCVProfile(w http.ResponseWriter, r *http.Request) {
	var raw string
	err := a.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, cvProfileKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, map[string]any{"profile": nil})
		return
	}
	if err != nil {
		httpError(w, err)
		return
	}
	writeJSON(w, map[string]any{"profile": json.RawMessage(raw)})
}

// PUT /api/cv/profile {profile, content} — зберегти профіль і текст оригінального CV.
// Якщо оригінального CV ще немає, створюється документ без файлу.
func (a *App) handlePutCVProfile(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Profile json.RawMessage `json:"profile"`
		Content string          `json:"content"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&in); err != nil || len(in.Profile) == 0 || !json.Valid(in.Profile) {
		badRequest(w, "потрібні profile і content")
		return
	}
	if strings.TrimSpace(in.Content) == "" {
		badRequest(w, "CV порожнє")
		return
	}
	tx, err := a.db.Begin()
	if err != nil {
		httpError(w, err)
		return
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO settings(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		cvProfileKey, string(in.Profile)); err != nil {
		httpError(w, err)
		return
	}
	var id int64
	err = tx.QueryRow(`SELECT id FROM documents WHERE kind = 'cv' AND original = 1 ORDER BY id LIMIT 1`).Scan(&id)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		res, err := tx.Exec(`INSERT INTO documents(kind, title, content, original) VALUES('cv', 'CV (з форми)', ?, 1)`, in.Content)
		if err != nil {
			httpError(w, err)
			return
		}
		id, _ = res.LastInsertId()
	case err != nil:
		httpError(w, err)
		return
	default:
		if _, err := tx.Exec(`UPDATE documents SET content = ? WHERE id = ?`, in.Content, id); err != nil {
			httpError(w, err)
			return
		}
	}
	if err := tx.Commit(); err != nil {
		httpError(w, err)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "document_id": id})
}

// POST /api/cv/profile/extract — розкласти текст оригінального CV на поля форми.
// Один запит до дешевшої моделі провайдерів CV (CV — персональні дані): ліміт моделі для CV не витрачається.
// Нічого не зберігає: форма показує результат, а зберігаєш ти.
func (a *App) handleExtractCVProfile(w http.ResponseWriter, r *http.Request) {
	if a.ai().AIProvider == "" {
		writeJSONStatus(w, http.StatusPreconditionFailed, map[string]string{"error": "Агент вимкнений: додай ключ у «Налаштуваннях»"})
		return
	}
	cvs, err := a.listDocuments(`kind = 'cv' AND original = 1`)
	if err != nil || len(cvs) == 0 || strings.TrimSpace(cvs[0].Content) == "" {
		badRequest(w, "Спершу завантаж оригінальне CV з текстом")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	prompt := fillPrompt(a.prompt("cv_extract"), map[string]string{"cv": cvs[0].Content})
	text, model, err := a.callChain(ctx, a.ai().cvLiteChain(), "You convert CVs into structured JSON. Never invent data.", prompt, 8192)
	if err != nil {
		writeJSONStatus(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	raw := jsonObjRe.FindString(text)
	var profile map[string]any
	if raw == "" || json.Unmarshal([]byte(raw), &profile) != nil {
		writeJSONStatus(w, http.StatusBadGateway, map[string]string{"error": fmt.Sprintf("модель повернула не JSON: %.200s", text)})
		return
	}
	writeJSON(w, map[string]any{"profile": profile, "model": model})
}

const defaultCVExtract = `Convert the CV below into a JSON object with exactly this shape (use "" or [] when the CV has nothing for a field):

{
  "name": "", "title": "", "location": "", "phone": "", "email": "",
  "links": [{"label": "LinkedIn", "url": "https://..."}],
  "summary": "",
  "experience": [{"title": "", "company": "", "location": "", "start": "MM/YYYY", "end": "MM/YYYY or Present", "tech": "comma-separated technologies", "bullets": [""]}],
  "projects": [{"name": "", "role": "", "url": "", "start": "", "end": "", "tech": "", "bullets": [""]}],
  "skills": [{"group": "", "items": "comma-separated skills"}],
  "education": [{"degree": "", "institution": "", "location": "", "start": "", "end": ""}],
  "certifications": [{"name": "", "issuer": "", "year": "", "url": ""}],
  "languages": [{"language": "", "level": ""}]
}

Rules: copy facts exactly, never invent anything; join lines broken by the PDF extraction into normal sentences;
give each skills line a short group name; put every URL from the CV (including the "Links:" block) into links with a label
such as LinkedIn or GitHub. Return ONLY the JSON object.

<cv>
{{cv}}
</cv>`
