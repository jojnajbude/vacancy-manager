package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Пошук рекрутерів для follow-up: parsers/recruiters.py бере контакти з опису
// вакансії й (якщо задано ключ Serper або Brave Search) шукає профілі LinkedIn рекрутерів
// компанії. Нові контакти додаються в contacts з позначкою в нотатці; ті, що вже
// є (той самий email, Telegram чи LinkedIn), не дублюються. Писати людям — тобі.

type foundContact struct {
	Contact
	Source     string `json:"source"`     // description | search
	Confidence string `json:"confidence"` // high | medium | low
}

type recruitersResult struct {
	Contacts []foundContact `json:"contacts"`
	Searched bool           `json:"searched"`
	Query    string         `json:"query"`
	Error    string         `json:"error"`
}

func (a *App) runRecruiters(ctx context.Context, v *Vacancy) (*recruitersResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	in, _ := json.Marshal(map[string]string{"company": v.Company, "title": v.Title, "description": v.Description})
	cmd := exec.CommandContext(ctx, a.cfg.Python, filepath.Join(a.cfg.ParsersDir, "recruiters.py"), "--stdin")
	cmd.Dir = a.cfg.ParsersDir
	cmd.Stdin = bytes.NewReader(in)
	// Ключ — через змінну середовища, не в аргументах (їх видно в списку процесів).
	s, _ := a.aiSettings()
	key := map[string]string{"serper": s.SerperKey, "brave": s.SearchKey}[s.searchProvider()]
	cmd.Env = append(os.Environ(), "SEARCH_PROVIDER="+s.searchProvider(), "SEARCH_API_KEY="+key)
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && len(ee.Stderr) > 0 {
			msg := strings.TrimSpace(string(ee.Stderr))
			if len(msg) > 300 {
				msg = msg[len(msg)-300:]
			}
			return nil, fmt.Errorf("пошук рекрутерів не вдався: %s", msg)
		}
		return nil, fmt.Errorf("пошук рекрутерів не вдався: %w", err)
	}
	var res recruitersResult
	if err := json.Unmarshal(out, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

func (a *App) searchProvider() string {
	s, _ := a.aiSettings()
	return s.searchProvider()
}

// contactKeys — за чим упізнаємо ту саму людину.
func contactKeys(c Contact) []string {
	var keys []string
	if e := strings.ToLower(strings.TrimSpace(c.Email)); e != "" {
		keys = append(keys, "e:"+e)
	}
	if t := strings.ToLower(strings.TrimLeft(strings.TrimPrefix(strings.TrimSpace(c.Telegram), "https://t.me/"), "@")); t != "" {
		keys = append(keys, "t:"+t)
	}
	if l := linkedinSlug(c.LinkedIn); l != "" {
		keys = append(keys, "l:"+l)
	}
	return keys
}

func linkedinSlug(u string) string {
	u = strings.ToLower(strings.TrimSpace(u))
	_, rest, ok := strings.Cut(u, "linkedin.com/in/")
	if !ok {
		return ""
	}
	rest, _, _ = strings.Cut(rest, "?")
	return strings.Trim(rest, "/")
}

type recruitersOutcome struct {
	Found    int    `json:"found"`
	Added    int    `json:"added"`
	Searched bool   `json:"searched"`
	Error    string `json:"error"`     // пошук не вдався, контакти з опису все одно додані
	NotFound bool   `json:"not_found"` // шукали й на LinkedIn — нікого, вакансію позначено
}

// findRecruiters шукає рекрутерів вакансії й додає нових у контакти.
func (a *App) findRecruiters(ctx context.Context, v *Vacancy) (*recruitersOutcome, error) {
	res, err := a.runRecruiters(ctx, v)
	if err != nil {
		return nil, err
	}
	existing, err := a.listContacts(v.ID)
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, c := range existing {
		for _, k := range contactKeys(c) {
			known[k] = true
		}
	}
	out := &recruitersOutcome{Found: len(res.Contacts), Searched: res.Searched, Error: res.Error}
	for _, f := range res.Contacts {
		keys := contactKeys(f.Contact)
		dup := len(keys) == 0
		for _, k := range keys {
			dup = dup || known[k]
		}
		if dup {
			continue
		}
		for _, k := range keys {
			known[k] = true
		}
		c := f.Contact
		if _, err := a.db.Exec(`INSERT INTO contacts(vacancy_id, name, role, email, telegram, linkedin, phone, notes)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?)`, v.ID, c.Name, c.Role, c.Email, c.Telegram, c.LinkedIn, c.Phone, c.Notes); err != nil {
			return nil, err
		}
		out.Added++
	}
	// Позначка «не знайдено» — лише коли шукали й на LinkedIn: без ключа пошуку
	// перевірено тільки опис, і з ключем варто спробувати ще раз.
	mark := ""
	if out.Searched && out.Error == "" && len(existing)+out.Added == 0 {
		mark = time.Now().UTC().Format(time.RFC3339)
	}
	if out.Searched || out.Added > 0 {
		if _, err := a.db.Exec(`UPDATE vacancies SET recruiters_not_found = ? WHERE id = ?`, mark, v.ID); err != nil {
			return nil, err
		}
	}
	out.NotFound = mark != ""
	log.Printf("recruiters: вакансія %d — знайдено %d, додано %d (пошук: %v)", v.ID, out.Found, out.Added, out.Searched)
	return out, nil
}

// POST /api/vacancies/{id}/recruiters/find — знайти рекрутерів і додати нових у контакти.
func (a *App) handleFindRecruiters(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	v, err := a.getVacancy(id)
	if err != nil {
		httpError(w, err)
		return
	}
	res, err := a.findRecruiters(r.Context(), v)
	if err != nil {
		writeJSONStatus(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, map[string]any{
		"found": res.Found, "added": res.Added, "searched": res.Searched,
		"search_key": a.searchProvider() != "", "error": res.Error,
	})
}
