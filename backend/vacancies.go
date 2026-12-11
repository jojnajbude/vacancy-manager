package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Vacancy struct {
	ID             int64    `json:"id"`
	Source         string   `json:"source"`
	ExternalID     string   `json:"external_id"`
	URL            string   `json:"url"`
	Title          string   `json:"title"`
	Company        string   `json:"company"`
	Specialization string   `json:"specialization"`
	Level          string   `json:"level"`
	Remote         bool     `json:"remote"`
	Office         bool     `json:"office"`
	Cities         []string `json:"cities"`
	Country        string   `json:"country"`
	Salary         string   `json:"salary"`
	Skills         []string `json:"skills"`
	Description    string   `json:"description,omitempty"`
	Experience     string   `json:"experience"`
	English        string   `json:"english"`
	PublishedAt    string   `json:"published_at"`
	FoundAt        string   `json:"found_at"`
	Status         string   `json:"status"`
	Starred        bool     `json:"starred"`
	Manual         bool     `json:"manual"`
	Notes          string   `json:"notes"`
	ResumeID       *int64   `json:"resume_id"`
	CoverLetterID  *int64   `json:"cover_letter_id"`
	AppliedAt      string   `json:"applied_at"`
	UpdatedAt      string   `json:"updated_at"`
	// Похідні поля для списків
	ResumeTitle      string `json:"resume_title"`
	CoverLetterTitle string `json:"cover_letter_title"`
	// Лише для view=all (сторінка «Усі вакансії»)
	Matches       *bool    `json:"matches,omitempty"`       // проходить фільтр стрічки
	CompanyScore  *float64 `json:"company_score,omitempty"` // оцінка компанії 0–10, якщо є
	ContactsCount int      `json:"contacts_count"`
	HasTailoredCV bool     `json:"has_tailored_cv"` // агент уже написав CV під цю вакансію
	HasFollowup   bool     `json:"has_followup"`    // є чернетка follow-up рекрутерам
	// Автоматичний пошук (з LinkedIn) нікого не знайшов, і контактів досі немає.
	RecruitersNotFound bool `json:"recruiters_not_found"`
	// Інші публікації тієї самої вакансії (інші сайти або інші міста того самого сайту).
	Links []VacancyLink `json:"links"`
}

const vacancyCols = `v.id, v.source, v.external_id, v.url, v.title, v.company, v.specialization, v.level,
	v.remote, v.office, v.cities, v.country, v.salary, v.skills, v.description, v.experience, v.english,
	v.published_at, v.found_at, v.status, v.starred, v.manual, v.notes, v.resume_id, v.cover_letter_id,
	v.applied_at, v.updated_at,
	COALESCE(r.title, ''), COALESCE(c.title, ''),
	(SELECT COUNT(*) FROM contacts ct WHERE ct.vacancy_id = v.id),
	EXISTS(SELECT 1 FROM documents td WHERE td.vacancy_id = v.id AND td.kind = 'cv'),
	EXISTS(SELECT 1 FROM followup_drafts fd WHERE fd.vacancy_id = v.id),
	v.recruiters_not_found != '' AND NOT EXISTS(SELECT 1 FROM contacts cn WHERE cn.vacancy_id = v.id),
	COALESCE((SELECT json_group_array(json_object('source', l.source, 'url', l.url, 'salary', l.salary))
		FROM vacancy_links l WHERE l.vacancy_id = v.id), '[]')`

const vacancyFrom = ` FROM vacancies v
	LEFT JOIN documents r ON r.id = v.resume_id
	LEFT JOIN documents c ON c.id = v.cover_letter_id`

type scanner interface{ Scan(dest ...any) error }

func scanVacancy(s scanner) (*Vacancy, error) {
	var v Vacancy
	var cities, skills, links string
	var resumeID, coverID sql.NullInt64
	err := s.Scan(&v.ID, &v.Source, &v.ExternalID, &v.URL, &v.Title, &v.Company, &v.Specialization, &v.Level,
		&v.Remote, &v.Office, &cities, &v.Country, &v.Salary, &skills, &v.Description, &v.Experience, &v.English,
		&v.PublishedAt, &v.FoundAt, &v.Status, &v.Starred, &v.Manual, &v.Notes, &resumeID, &coverID,
		&v.AppliedAt, &v.UpdatedAt, &v.ResumeTitle, &v.CoverLetterTitle, &v.ContactsCount, &v.HasTailoredCV, &v.HasFollowup, &v.RecruitersNotFound, &links)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(cities), &v.Cities)
	_ = json.Unmarshal([]byte(skills), &v.Skills)
	_ = json.Unmarshal([]byte(links), &v.Links)
	if v.Links == nil {
		v.Links = []VacancyLink{}
	}
	if v.Cities == nil {
		v.Cities = []string{}
	}
	if v.Skills == nil {
		v.Skills = []string{}
	}
	if resumeID.Valid {
		v.ResumeID = &resumeID.Int64
	}
	if coverID.Valid {
		v.CoverLetterID = &coverID.Int64
	}
	return &v, nil
}

func (a *App) queryVacancies(where string, args ...any) ([]*Vacancy, error) {
	rows, err := a.db.Query(`SELECT `+vacancyCols+vacancyFrom+` WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Vacancy{}
	for rows.Next() {
		v, err := scanVacancy(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (a *App) getVacancy(id int64) (*Vacancy, error) {
	return scanVacancy(a.db.QueryRow(`SELECT `+vacancyCols+vacancyFrom+` WHERE v.id = ?`, id))
}

// newMatching — нові вакансії, що проходять поточні фільтри (стрічка «Нові»).
func (a *App) newMatching(f Filters) ([]*Vacancy, error) {
	all, err := a.queryVacancies(`v.status = 'new'`)
	if err != nil {
		return nil, err
	}
	out := all[:0]
	for _, v := range all {
		if f.matches(v) {
			out = append(out, v)
		}
	}
	sortByDate(out)
	return out, nil
}

func sortByDate(vs []*Vacancy) {
	key := func(v *Vacancy) string {
		if v.PublishedAt != "" {
			return v.PublishedAt
		}
		return v.FoundAt
	}
	sort.SliceStable(vs, func(i, j int) bool { return key(vs[i]) > key(vs[j]) })
}

// GET /api/vacancies?view=feed&tab=new|not_interested|saved  або  view=board  або view=all
func (a *App) handleListVacancies(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	full := q.Get("full") == "1"
	var list []*Vacancy
	var err error
	switch q.Get("view") {
	case "feed":
		switch q.Get("tab") {
		case "not_interested":
			list, err = a.queryVacancies(`v.status = 'not_interested' ORDER BY v.updated_at DESC`)
		case "saved":
			list, err = a.queryVacancies(`v.starred = 1 AND v.status = 'new' ORDER BY v.updated_at DESC`)
		default:
			list, err = a.newMatching(getSetting(a.db, "filters", defaultFilters()))
		}
	case "board":
		list, err = a.queryVacancies(`v.status NOT IN ('new', 'not_interested') ORDER BY v.updated_at DESC`)
	default:
		list, err = a.queryVacancies(`1 = 1 ORDER BY v.found_at DESC LIMIT 5000`)
		if err == nil {
			a.annotateAll(list)
		}
	}
	if err != nil {
		httpError(w, err)
		return
	}
	if s := strings.TrimSpace(q.Get("q")); s != "" {
		s = strings.ToLower(s)
		filtered := list[:0]
		for _, v := range list {
			if strings.Contains(strings.ToLower(v.Title+" "+v.Company+" "+v.Notes), s) {
				filtered = append(filtered, v)
			}
		}
		list = filtered
	}
	if !full {
		for _, v := range list {
			v.Description = ""
		}
	}
	writeJSON(w, list)
}

type VacancyDetail struct {
	*Vacancy
	Contacts  []Contact      `json:"contacts"`
	History   []HistoryEntry `json:"history"`
	Documents []Document     `json:"documents"` // документи, адаптовані під цю вакансію
	Followup  *Followup      `json:"followup"`  // чернетка follow-up рекрутерам; null — ще немає
}

type HistoryEntry struct {
	From string `json:"from"`
	To   string `json:"to"`
	At   string `json:"at"`
}

func (a *App) handleGetVacancy(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	v, err := a.getVacancy(id)
	if err != nil {
		httpError(w, err)
		return
	}
	d := VacancyDetail{Vacancy: v}
	d.Contacts, err = a.listContacts(id)
	if err != nil {
		httpError(w, err)
		return
	}
	if d.Followup, err = a.getFollowup(id); err != nil {
		httpError(w, err)
		return
	}
	rows, err := a.db.Query(`SELECT from_status, to_status, at FROM status_history WHERE vacancy_id = ? ORDER BY id`, id)
	if err != nil {
		httpError(w, err)
		return
	}
	d.History = []HistoryEntry{}
	for rows.Next() {
		var h HistoryEntry
		if err := rows.Scan(&h.From, &h.To, &h.At); err == nil {
			d.History = append(d.History, h)
		}
	}
	rows.Close()
	d.Documents, err = a.listDocuments(`vacancy_id = ?`, id)
	if err != nil {
		httpError(w, err)
		return
	}
	a.addCvChecks(d.Documents)
	writeJSON(w, d)
}

type VacancyInput struct {
	URL            *string   `json:"url"`
	Title          *string   `json:"title"`
	Company        *string   `json:"company"`
	Specialization *string   `json:"specialization"`
	Level          *string   `json:"level"`
	Remote         *bool     `json:"remote"`
	Office         *bool     `json:"office"`
	Cities         *[]string `json:"cities"`
	Country        *string   `json:"country"`
	Salary         *string   `json:"salary"`
	Skills         *[]string `json:"skills"`
	Description    *string   `json:"description"`
	Status         *string   `json:"status"`
	Starred        *bool     `json:"starred"`
	Notes          *string   `json:"notes"`
	ResumeID       *int64    `json:"resume_id"`
	CoverLetterID  *int64    `json:"cover_letter_id"`
	ClearResume    bool      `json:"clear_resume"`
	ClearCover     bool      `json:"clear_cover_letter"`
}

// POST /api/vacancies — «Зовнішня вакансія»: додана вручну.
func (a *App) handleCreateVacancy(w http.ResponseWriter, r *http.Request) {
	var in VacancyInput
	if !readJSON(w, r, &in) {
		return
	}
	if in.Title == nil || strings.TrimSpace(*in.Title) == "" {
		badRequest(w, "title is required")
		return
	}
	status := StatusApplied
	if in.Status != nil {
		if !validStatuses[*in.Status] {
			badRequest(w, "invalid status")
			return
		}
		status = *in.Status
	}
	ext := fmt.Sprintf("manual-%d", time.Now().UnixNano())
	res, err := a.db.Exec(`INSERT INTO vacancies(source, external_id, title, status, manual, published_at) VALUES('manual', ?, ?, ?, 1, ?)`,
		ext, strings.TrimSpace(*in.Title), status, nowUTC())
	if err != nil {
		httpError(w, err)
		return
	}
	id, _ := res.LastInsertId()
	in.Title, in.Status = nil, nil
	if err := a.applyPatch(id, in); err != nil {
		httpError(w, err)
		return
	}
	if status != StatusNew && status != StatusNotInterested && status != StatusShortlist {
		a.db.Exec(`UPDATE vacancies SET applied_at = ? WHERE id = ?`, nowUTC(), id)
	}
	a.db.Exec(`INSERT INTO status_history(vacancy_id, from_status, to_status) VALUES(?, '', ?)`, id, status)
	v, err := a.getVacancy(id)
	if err != nil {
		httpError(w, err)
		return
	}
	writeJSONStatus(w, http.StatusCreated, v)
}

func (a *App) handlePatchVacancy(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in VacancyInput
	if !readJSON(w, r, &in) {
		return
	}
	if in.Status != nil && !validStatuses[*in.Status] {
		badRequest(w, "invalid status")
		return
	}
	if err := a.applyPatch(id, in); err != nil {
		httpError(w, err)
		return
	}
	v, err := a.getVacancy(id)
	if err != nil {
		httpError(w, err)
		return
	}
	writeJSON(w, v)
}

func (a *App) applyPatch(id int64, in VacancyInput) error {
	sets := []string{}
	args := []any{}
	add := func(col string, val any) {
		sets = append(sets, col+" = ?")
		args = append(args, val)
	}
	strField := func(col string, p *string) {
		if p != nil {
			add(col, strings.TrimSpace(*p))
		}
	}
	strField("url", in.URL)
	strField("title", in.Title)
	strField("company", in.Company)
	strField("specialization", in.Specialization)
	strField("level", in.Level)
	strField("country", in.Country)
	strField("salary", in.Salary)
	strField("description", in.Description)
	strField("notes", in.Notes)
	if in.Remote != nil {
		add("remote", *in.Remote)
	}
	if in.Office != nil {
		add("office", *in.Office)
	}
	if in.Starred != nil {
		add("starred", *in.Starred)
	}
	if in.Cities != nil {
		b, _ := json.Marshal(*in.Cities)
		add("cities", string(b))
	}
	if in.Skills != nil {
		b, _ := json.Marshal(*in.Skills)
		add("skills", string(b))
	}
	if in.ResumeID != nil {
		add("resume_id", *in.ResumeID)
	} else if in.ClearResume {
		add("resume_id", nil)
	}
	if in.CoverLetterID != nil {
		add("cover_letter_id", *in.CoverLetterID)
	} else if in.ClearCover {
		add("cover_letter_id", nil)
	}

	var prev, appliedAt string
	if err := a.db.QueryRow(`SELECT status, applied_at FROM vacancies WHERE id = ?`, id).Scan(&prev, &appliedAt); err != nil {
		return err
	}
	statusChanged := in.Status != nil && *in.Status != prev
	if statusChanged {
		add("status", *in.Status)
		if appliedAt == "" && *in.Status != StatusNew && *in.Status != StatusNotInterested && *in.Status != StatusShortlist {
			add("applied_at", nowUTC())
		}
	}
	if len(sets) == 0 {
		return nil
	}
	add("updated_at", nowUTC())
	args = append(args, id)
	if _, err := a.db.Exec(`UPDATE vacancies SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...); err != nil {
		return err
	}
	if statusChanged {
		_, err := a.db.Exec(`INSERT INTO status_history(vacancy_id, from_status, to_status) VALUES(?, ?, ?)`, id, prev, *in.Status)
		return err
	}
	return nil
}

func (a *App) handleDeleteVacancy(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if _, err := a.db.Exec(`DELETE FROM vacancies WHERE id = ?`, id); err != nil {
		httpError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- Ingest від парсерів ----------

type IngestVacancy struct {
	ExternalID     string   `json:"external_id"`
	URL            string   `json:"url"`
	Title          string   `json:"title"`
	Company        string   `json:"company"`
	Specialization string   `json:"specialization"`
	Level          string   `json:"level"`
	Remote         bool     `json:"remote"`
	Office         bool     `json:"office"`
	Cities         []string `json:"cities"`
	Country        string   `json:"country"`
	Salary         string   `json:"salary"`
	Skills         []string `json:"skills"`
	Description    string   `json:"description"`
	Experience     string   `json:"experience"`
	English        string   `json:"english"`
	PublishedAt    string   `json:"published_at"`
}

type IngestRequest struct {
	Source    string          `json:"source"`
	Vacancies []IngestVacancy `json:"vacancies"`
}

// POST /api/ingest — нові вакансії додаються зі статусом new; уже відомі
// оновлюються лише в полях опису, статус і твої нотатки не чіпаються.
func (a *App) handleIngest(w http.ResponseWriter, r *http.Request) {
	var req IngestRequest
	if !readJSON(w, r, &req) {
		return
	}
	if req.Source == "" {
		badRequest(w, "source is required")
		return
	}
	inserted, updated, duplicates := 0, 0, 0
	for _, iv := range req.Vacancies {
		if iv.ExternalID == "" || iv.Title == "" {
			continue
		}
		cities, _ := json.Marshal(nonNil(iv.Cities))
		skills, _ := json.Marshal(nonNil(iv.Skills))
		var exists int
		_ = a.db.QueryRow(`SELECT COUNT(*) FROM vacancies WHERE source = ? AND external_id = ?`, req.Source, iv.ExternalID).Scan(&exists)
		if exists == 0 {
			// Уже відома як додаткова публікація — оновлюємо посилання; або та сама вакансія
			// (компанія + назва за 60 днів) з іншого сайту чи іншого міста — дописуємо до неї.
			var target int64
			_ = a.db.QueryRow(`SELECT vacancy_id FROM vacancy_links WHERE source = ? AND external_id = ?`, req.Source, iv.ExternalID).Scan(&target)
			isNewLink := target == 0
			if target == 0 {
				target = findSameVacancy(a.db, iv.Company, iv.Title)
			}
			if target != 0 {
				tx, err := a.db.Begin()
				if err != nil {
					httpError(w, err)
					return
				}
				if err := absorbInto(tx, target, req.Source, iv.ExternalID, iv.URL, iv.Salary, iv.Cities, iv.Remote, iv.Office); err != nil {
					tx.Rollback()
					httpError(w, err)
					return
				}
				if err := tx.Commit(); err != nil {
					httpError(w, err)
					return
				}
				if isNewLink {
					duplicates++
				} else {
					updated++
				}
				continue
			}
		}
		_, err := a.db.Exec(`INSERT INTO vacancies(source, external_id, url, title, company, specialization, level, remote, office,
				cities, country, salary, skills, description, experience, english, published_at)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(source, external_id) DO UPDATE SET
				url = excluded.url, title = excluded.title,
				company = CASE WHEN excluded.company <> '' THEN excluded.company ELSE vacancies.company END,
				level = CASE WHEN excluded.level <> '' THEN excluded.level ELSE vacancies.level END,
				remote = MAX(vacancies.remote, excluded.remote), office = MAX(vacancies.office, excluded.office),
				cities = CASE WHEN excluded.cities <> '[]' THEN excluded.cities ELSE vacancies.cities END,
				country = CASE WHEN excluded.country <> '' THEN excluded.country ELSE vacancies.country END,
				salary = CASE WHEN excluded.salary <> '' THEN excluded.salary ELSE vacancies.salary END,
				skills = excluded.skills,
				description = CASE WHEN excluded.description <> '' THEN excluded.description ELSE vacancies.description END,
				experience = excluded.experience, english = excluded.english`,
			req.Source, iv.ExternalID, iv.URL, iv.Title, iv.Company, iv.Specialization, iv.Level, iv.Remote, iv.Office,
			string(cities), iv.Country, iv.Salary, string(skills), iv.Description, iv.Experience, iv.English, iv.PublishedAt)
		if err != nil {
			httpError(w, err)
			return
		}
		if exists == 0 {
			inserted++
		} else {
			updated++
		}
	}
	writeJSON(w, map[string]int{"received": len(req.Vacancies), "inserted": inserted, "updated": updated, "duplicates": duplicates})
}

// GET /api/ingest/known?source=djinni — щоб парсер не тягнув сторінки вже відомих вакансій.
func (a *App) handleKnownIDs(w http.ResponseWriter, r *http.Request) {
	src := r.URL.Query().Get("source")
	rows, err := a.db.Query(`SELECT external_id FROM vacancies WHERE source = ? AND company <> ''
		UNION SELECT external_id FROM vacancy_links WHERE source = ?`, src, src)
	if err != nil {
		httpError(w, err)
		return
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var s string
		if rows.Scan(&s) == nil {
			ids = append(ids, s)
		}
	}
	writeJSON(w, ids)
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func nowUTC() string { return time.Now().UTC().Format("2006-01-02T15:04:05Z") }

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		badRequest(w, "bad id")
		return 0, false
	}
	return id, true
}

var errNotFound = errors.New("not found")

// annotateAll додає до списку «Усі вакансії» відповідність фільтру й оцінку компанії.
func (a *App) annotateAll(list []*Vacancy) {
	f := getSetting(a.db, "filters", defaultFilters())
	scores := map[string]float64{}
	if rows, err := a.db.Query(`SELECT key, score FROM companies WHERE score IS NOT NULL`); err == nil {
		for rows.Next() {
			var k string
			var s float64
			if rows.Scan(&k, &s) == nil {
				scores[k] = s
			}
		}
		rows.Close()
	}
	for _, v := range list {
		m := f.matches(v)
		v.Matches = &m
		if s, ok := scores[companyKey(v)]; ok {
			v.CompanyScore = &s
		}
	}
}
