package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"
)

// Чернетка follow-up для рекрутерів вакансії: одна на вакансію, з {name} замість
// імені — інтерфейс підставляє ім'я кожного контакту. Пише модель оцінки компаній
// (Flash Lite), щоб не витрачати квоту моделі для CV. Надсилає повідомлення людина.

const followupSchema = `
CREATE TABLE IF NOT EXISTS followup_drafts (
	vacancy_id INTEGER PRIMARY KEY REFERENCES vacancies(id) ON DELETE CASCADE,
	subject    TEXT NOT NULL DEFAULT '',
	message    TEXT NOT NULL DEFAULT '',
	short      TEXT NOT NULL DEFAULT '',   -- запрошення в LinkedIn, до 300 символів
	model      TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);
`

const linkedinNoteLimit = 300

type Followup struct {
	Subject   string `json:"subject"`
	Message   string `json:"message"`
	Short     string `json:"short"`
	Model     string `json:"model"`
	UpdatedAt string `json:"updated_at"`
}

func (a *App) getFollowup(vacancyID int64) (*Followup, error) {
	var f Followup
	err := a.db.QueryRow(`SELECT subject, message, short, model, updated_at FROM followup_drafts WHERE vacancy_id = ?`, vacancyID).
		Scan(&f.Subject, &f.Message, &f.Short, &f.Model, &f.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &f, err
}

func (a *App) saveFollowup(vacancyID int64, f Followup) error {
	_, err := a.db.Exec(`INSERT INTO followup_drafts(vacancy_id, subject, message, short, model, updated_at)
		VALUES(?, ?, ?, ?, ?, strftime('%Y-%m-%dT%H:%M:%SZ','now'))
		ON CONFLICT(vacancy_id) DO UPDATE SET subject = excluded.subject, message = excluded.message,
			short = excluded.short, model = excluded.model, updated_at = excluded.updated_at`,
		vacancyID, f.Subject, f.Message, f.Short, f.Model)
	return err
}

// followupCV — CV, адаптоване під цю вакансію (найновіше), інакше оригінальне.
func (a *App) followupCV(vacancyID int64) string {
	for _, where := range []string{`kind = 'cv' AND vacancy_id = ?`, `kind = 'cv' AND original = 1`} {
		args := []any{}
		if strings.Contains(where, "?") {
			args = append(args, vacancyID)
		}
		docs, err := a.listDocuments(where, args...)
		if err != nil {
			continue
		}
		for _, d := range docs { // listDocuments — від найновішого
			if c := strings.TrimSpace(d.Content); c != "" {
				return truncRunes(c, 6000)
			}
		}
	}
	return ""
}

func truncRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// writeFollowup просить модель написати чернетку й зберігає її.
func (a *App) writeFollowup(ctx context.Context, v *Vacancy) (*Followup, error) {
	cv := a.followupCV(v.ID)
	if cv == "" {
		return nil, errors.New("Спершу завантаж оригінальне CV з текстом (сторінка «Мої CV»)")
	}
	contacts, _ := a.listContacts(v.ID)
	var people []string
	for _, c := range contacts {
		if line := strings.TrimSpace(strings.Join(nonEmpty(c.Name, c.Role), ", ")); line != "" {
			people = append(people, "- "+line)
		}
	}
	applied := v.AppliedAt
	if len(applied) >= 10 {
		applied = applied[:10]
	}
	prompt := fillPrompt(a.prompt("followup_task"), map[string]string{
		"cv": cv, "title": v.Title, "company": v.Company, "vacancy": truncRunes(stripHTML(v.Description), 6000),
		"applied_at": or(applied, "unknown"), "today": time.Now().Format("2006-01-02"),
		"contacts": or(strings.Join(people, "\n"), "(no names known)"),
	})
	text, model, err := a.callChain(ctx, a.ai().companyChain(), a.prompt("followup_system"), prompt, 4096)
	if err != nil {
		return nil, err
	}
	raw := jsonObjRe.FindString(text)
	var f Followup
	if raw == "" || json.Unmarshal([]byte(raw), &f) != nil || strings.TrimSpace(f.Message) == "" {
		return nil, fmt.Errorf("модель повернула відповідь не в тому форматі: %.200s", text)
	}
	f.Subject, f.Message, f.Short = strings.TrimSpace(f.Subject), strings.TrimSpace(f.Message), strings.TrimSpace(f.Short)
	if r := []rune(f.Short); len(r) > linkedinNoteLimit {
		f.Short = string(r[:linkedinNoteLimit-1]) + "…"
	}
	f.Model = model
	if err := a.saveFollowup(v.ID, f); err != nil {
		return nil, err
	}
	return a.getFollowup(v.ID)
}

func nonEmpty(xs ...string) []string {
	var out []string
	for _, x := range xs {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

// POST /api/vacancies/{id}/followup — написати (або переписати) чернетку.
func (a *App) handleWriteFollowup(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if a.ai().AIProvider == "" {
		writeJSONStatus(w, http.StatusPreconditionFailed, map[string]string{"error": "Агент вимкнений: додай ключ Gemini або Claude на сторінці «Налаштування»"})
		return
	}
	v, err := a.getVacancy(id)
	if err != nil {
		httpError(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	f, err := a.writeFollowup(ctx, v)
	if err != nil {
		writeJSONStatus(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	log.Printf("followup: вакансія %d — чернетка готова (%s)", id, f.Model)
	writeJSON(w, f)
}

// PUT /api/vacancies/{id}/followup — зберегти правки чернетки.
func (a *App) handleSaveFollowup(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in Followup
	if !readJSON(w, r, &in) {
		return
	}
	old, err := a.getFollowup(id)
	if err != nil {
		httpError(w, err)
		return
	}
	if old != nil {
		in.Model = old.Model
	}
	if err := a.saveFollowup(id, in); err != nil {
		httpError(w, err)
		return
	}
	f, err := a.getFollowup(id)
	if err != nil {
		httpError(w, err)
		return
	}
	writeJSON(w, f)
}

const defaultFollowupSystem = `You write short follow-up messages from a software engineer to recruiters about a job they already applied for.
The message must sound like a real person writing in a chat: plain words, short sentences, no buzzwords, no flattery,
no "I hope this message finds you well", no "Dear Hiring Manager". Never invent facts: use only what the CV and the vacancy say.`

const defaultFollowupTask = `The candidate applied to this vacancy on {{applied_at}} (today is {{today}}) and wants to follow up with the recruiters personally.

Write in English, unless the vacancy description is written in Ukrainian; then write in Ukrainian.

Return ONLY a JSON object:
{
  "subject": "email subject, up to 8 words, mentions the role",
  "message": "the follow-up message for LinkedIn chat or email",
  "short": "LinkedIn connection note, at most 280 characters including spaces"
}

Rules for "message":
- Start with exactly "Hi {name}," (keep {name} as is: the app puts each recruiter's first name there).
- 60–110 words, 3 short paragraphs at most.
- Say which role you applied for and roughly when.
- Give 1–2 concrete facts from the CV that match the main requirements of the vacancy (stack, years, a result). No lists.
- Ask one simple question: whether the application reached the team, or what the next steps are.
- End with a short thanks and the candidate's first name from the CV.

Rules for "short": also start with "Hi {name}," and mention the role and one strongest match; no sign-off needed.

Recruiters at the company (may be empty):
{{contacts}}

<vacancy title="{{title}}" company="{{company}}">
{{vacancy}}
</vacancy>

<cv>
{{cv}}
</cv>`

// ---------- Пакет: кілька вакансій зі стадії «Відгуки» ----------

const followupBatchMax = 15

type followupBatchItem struct {
	ID       int64  `json:"id"`
	Company  string `json:"company"`
	Title    string `json:"title"`
	Added    int    `json:"added"`     // нових контактів
	Contacts int    `json:"contacts"`  // усього контактів після пошуку
	Draft    string `json:"draft"`     // written | kept (вже була, не переписуємо) | skipped (нема кому писати) | error
	NotFound bool   `json:"not_found"` // рекрутерів не знайдено, вакансію позначено
	Error    string `json:"error"`
}

// writeFollowups пише чернетки для кількох вакансій одним запитом до моделі.
func (a *App) writeFollowups(ctx context.Context, vs []*Vacancy) (map[int64]error, string, error) {
	cvs, err := a.listDocuments(`kind = 'cv' AND original = 1`)
	if err != nil || len(cvs) == 0 || strings.TrimSpace(cvs[0].Content) == "" {
		return nil, "", errors.New("Спершу завантаж оригінальне CV з текстом (сторінка «Мої CV»)")
	}
	var b strings.Builder
	for _, v := range vs {
		contacts, _ := a.listContacts(v.ID)
		var people []string
		for _, c := range contacts {
			if line := strings.Join(nonEmpty(c.Name, c.Role), ", "); line != "" {
				people = append(people, line)
			}
		}
		applied := v.AppliedAt
		if len(applied) >= 10 {
			applied = applied[:10]
		}
		fmt.Fprintf(&b, "<vacancy id=\"%d\" title=%q company=%q applied_at=%q>\nRecruiters: %s\n%s\n</vacancy>\n\n",
			v.ID, v.Title, v.Company, or(applied, "unknown"), or(strings.Join(people, "; "), "(no names known)"),
			truncRunes(stripHTML(v.Description), 4000))
	}
	prompt := fillPrompt(a.prompt("followup_batch"), map[string]string{
		"cv": truncRunes(cvs[0].Content, 8000), "today": time.Now().Format("2006-01-02"),
		"count": fmt.Sprint(len(vs)), "vacancies": b.String(),
	})
	text, model, err := a.callChain(ctx, a.ai().companyChain(), a.prompt("followup_system"), prompt, 16384)
	if err != nil {
		return nil, "", err
	}
	var list []struct {
		ID int64 `json:"id"`
		Followup
	}
	raw := jsonArrRe.FindString(text)
	if raw == "" || json.Unmarshal([]byte(raw), &list) != nil {
		return nil, model, fmt.Errorf("модель повернула відповідь не в тому форматі: %.200s", text)
	}
	got := map[int64]Followup{}
	for _, it := range list {
		got[it.ID] = it.Followup
	}
	errs := map[int64]error{}
	for _, v := range vs {
		f, ok := got[v.ID]
		if !ok || strings.TrimSpace(f.Message) == "" {
			errs[v.ID] = errors.New("модель пропустила цю вакансію")
			continue
		}
		f.Subject, f.Message, f.Short = strings.TrimSpace(f.Subject), strings.TrimSpace(f.Message), strings.TrimSpace(f.Short)
		if r := []rune(f.Short); len(r) > linkedinNoteLimit {
			f.Short = string(r[:linkedinNoteLimit-1]) + "…"
		}
		f.Model = model
		if err := a.saveFollowup(v.ID, f); err != nil {
			errs[v.ID] = err
		}
	}
	return errs, model, nil
}

// POST /api/followup/batch {ids, find, write} — знайти рекрутерів і написати чернетки пачкою.
// Чернетки, які вже є, не переписуються: у них можуть бути твої правки.
func (a *App) handleFollowupBatch(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs   []int64 `json:"ids"`
		Find  bool    `json:"find"`
		Write bool    `json:"write"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if len(in.IDs) == 0 {
		badRequest(w, "Не вибрано жодної вакансії")
		return
	}
	if len(in.IDs) > followupBatchMax {
		badRequest(w, fmt.Sprintf("За раз — до %d вакансій", followupBatchMax))
		return
	}
	if in.Write && a.ai().AIProvider == "" {
		writeJSONStatus(w, http.StatusPreconditionFailed, map[string]string{"error": "Агент вимкнений: додай ключ Gemini або Claude на сторінці «Налаштування»"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()

	items := []*followupBatchItem{}
	var toWrite []*Vacancy
	for _, id := range in.IDs {
		v, err := a.getVacancy(id)
		if err != nil {
			items = append(items, &followupBatchItem{ID: id, Draft: "error", Error: err.Error()})
			continue
		}
		it := &followupBatchItem{ID: id, Company: v.Company, Title: v.Title}
		items = append(items, it)
		if in.Find {
			res, err := a.findRecruiters(ctx, v)
			switch {
			case err != nil:
				it.Error = err.Error()
			default:
				it.Added = res.Added
				it.NotFound = res.NotFound
				if res.Error != "" {
					it.Error = res.Error
				}
			}
		}
		contacts, _ := a.listContacts(id)
		it.Contacts = len(contacts)
		if !in.Write {
			continue
		}
		if f, _ := a.getFollowup(id); f != nil {
			it.Draft = "kept"
		} else if it.Contacts == 0 {
			it.Draft = "skipped"
		} else {
			toWrite = append(toWrite, v)
		}
	}

	model := ""
	if len(toWrite) > 0 {
		errs, m, err := a.writeFollowups(ctx, toWrite)
		model = m
		for _, it := range items {
			for _, v := range toWrite {
				if v.ID != it.ID {
					continue
				}
				if e := errs[v.ID]; err != nil || e != nil {
					it.Draft = "error"
					if err != nil {
						e = err
					}
					it.Error = strings.TrimSpace(it.Error + " " + e.Error())
				} else {
					it.Draft = "written"
				}
			}
		}
	}
	log.Printf("followup batch: %d вакансій, чернеток пишемо %d (%s)", len(items), len(toWrite), model)
	writeJSON(w, map[string]any{"items": items, "model": model, "search": a.searchProvider() != ""})
}

const defaultFollowupBatch = `The candidate applied to the {{count}} vacancies below (today is {{today}}) and wants to follow up with their recruiters personally.
Write one follow-up for each vacancy.

For each vacancy write in English, unless its description is written in Ukrainian; then write in Ukrainian.

Return ONLY a JSON array, one object per vacancy, in the same order:
[
  {
    "id": <the vacancy id from the tag>,
    "subject": "email subject, up to 8 words, mentions the role",
    "message": "the follow-up message for LinkedIn chat or email",
    "short": "LinkedIn connection note, at most 280 characters including spaces"
  }
]

Rules for "message":
- Start with exactly "Hi {name}," (keep {name} as is: the app puts each recruiter's first name there).
- 60–110 words, 3 short paragraphs at most.
- Say which role you applied for and roughly when.
- Give 1–2 concrete facts from the CV that match the main requirements of that vacancy (stack, years, a result). No lists.
- Ask one simple question: whether the application reached the team, or what the next steps are.
- End with a short thanks and the candidate's first name from the CV.
- Each message must be about its own vacancy: do not reuse the same sentences across vacancies.

Rules for "short": also start with "Hi {name}," and mention the role and one strongest match; no sign-off needed.

<cv>
{{cv}}
</cv>

{{vacancies}}`
