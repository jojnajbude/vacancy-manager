package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"
	"unicode/utf8"
)

// Оцінка компаній пачкою: дані кожної компанії збираємо окремо (це скрапінг DOU,
// без моделі), а оцінюємо всіх одним запитом до COMPANY_MODEL.

const companyBatchPrompt = `Today: %s
Assess each of the %d companies below as an employer, independently of each other.

%s

Return ONLY a JSON array, no markdown, with one object per company, in the same order:
[{"key": "<the key from the company tag>", "score": number 0-10 with one decimal, "summary": "2-3 sentences",
  "pros": ["..."], "cons": ["..."], "red_flags": ["..."], "confidence": "low" | "medium" | "high"}]
pros/cons: up to 5 items each; red_flags: only serious recurring problems, may be empty.`

// Скільки відгуків і тексту на компанію передаємо в пакеті, щоб уміститись у хвилинний ліміт токенів.
const (
	batchReviewsPerCompany = 30
	batchReviewChars       = 1200
)

func companySection(key string, d *companyData) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "<company key=%q>\nCOMPANY: %s\nSize: %s\nOffices: %s\nSite: %s\nAbout:\n%s\n\n", key, d.Name, d.Size, d.Offices, d.Site, d.About)
	reviews := d.Reviews
	if len(reviews) > batchReviewsPerCompany {
		reviews = reviews[:batchReviewsPerCompany]
	}
	fmt.Fprintf(&sb, "REVIEWS on DOU: %d in total, %d below (newest first; \"archived\" = old archive):\n", d.ReviewsTotal, len(reviews))
	for _, r := range reviews {
		flags := []string{}
		if r.Archived {
			flags = append(flags, "archived")
		}
		if r.CompanyReplied {
			flags = append(flags, "company replied")
		}
		if r.Supports > 0 {
			flags = append(flags, fmt.Sprintf("%d supports", r.Supports))
		}
		role := r.Role
		if role == "" {
			role = "role not given"
		}
		text := r.Text
		if utf8.RuneCountInString(text) > batchReviewChars {
			text = string([]rune(text)[:batchReviewChars]) + "…"
		}
		fmt.Fprintf(&sb, "- [%s | %s | %s] %s\n", r.Date, role, strings.Join(flags, ", "), text)
	}
	sb.WriteString("</company>\n")
	return sb.String()
}

// rateCompany оцінює одну компанію (кнопка «Оцінити» без інших задач у черзі).
func (a *App) rateCompany(ctx context.Context, key string) (string, error) {
	failed, model, err := a.rateCompanies(ctx, []string{key})
	if err != nil {
		return "", err
	}
	return model, failed[key]
}

// rateCompanies збирає дані компаній і оцінює їх одним запитом.
// failed — компанії з помилкою; err — коли не вдалося нічого (модель не відповіла).
func (a *App) rateCompanies(ctx context.Context, keys []string) (map[string]error, string, error) {
	if a.cfg.AIProvider == "" {
		return nil, "", errors.New("Агент вимкнений: додай GEMINI_API_KEY у файл .env і перезапусти бекенд")
	}
	failed := map[string]error{}
	var sections []string
	var toRate []string
	for _, key := range keys {
		d, err := a.fetchCompany(ctx, key)
		if err != nil {
			if ctx.Err() != nil {
				return nil, "", ctx.Err()
			}
			failed[key] = err
			continue
		}
		info, _ := json.Marshal(map[string]any{"size": d.Size, "offices": d.Offices, "site": d.Site, "reviews_total": d.ReviewsTotal})
		if _, err := a.db.Exec(`INSERT INTO companies(key, name, url, info, fetched_at) VALUES(?, ?, ?, ?, ?)
			ON CONFLICT(key) DO UPDATE SET name = excluded.name, url = excluded.url, info = excluded.info, fetched_at = excluded.fetched_at`,
			key, d.Name, d.URL, string(info), nowUTC()); err != nil {
			failed[key] = err
			continue
		}
		// Без відгуків оцінювати нема з чого — модель не питаємо.
		if len(d.Reviews) == 0 {
			v, _ := json.Marshal(CompanyVerdict{Summary: "На DOU немає відгуків про цю компанію, тож оцінити її як роботодавця нема з чого.", Confidence: "low"})
			if _, err := a.db.Exec(`UPDATE companies SET score = NULL, verdict = ?, model = '', rated_at = ? WHERE key = ?`, string(v), nowUTC(), key); err != nil {
				failed[key] = err
			}
			continue
		}
		sections = append(sections, companySection(key, d))
		toRate = append(toRate, key)
	}
	if len(toRate) == 0 {
		if len(failed) == len(keys) && len(keys) > 0 {
			return failed, "", failed[keys[0]]
		}
		return failed, "", nil
	}

	prompt := fmt.Sprintf(companyBatchPrompt, time.Now().Format("2006-01-02"), len(toRate), strings.Join(sections, "\n"))
	text, model, err := a.callChain(ctx, a.cfg.companyChain(), a.companyInstructions(), prompt, min(65536, 4096+len(toRate)*1500))
	if err != nil {
		return nil, "", err
	}
	verdicts, err := parseCompanyVerdicts(text)
	if err != nil {
		return nil, "", err
	}
	byKey := map[string]rawVerdict{}
	for i, v := range verdicts {
		if v.Score == nil {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(v.Key))
		if k == "" && len(toRate) == 1 && i == 0 {
			k = toRate[0] // одна компанія — ключ модель могла й не повторити
		}
		byKey[k] = v
	}
	for _, key := range toRate {
		v, ok := byKey[key]
		if !ok {
			failed[key] = errors.New("модель не повернула оцінку цієї компанії в пакеті — спробуй ще раз")
			continue
		}
		score, verdict := v.normalize()
		js, _ := json.Marshal(verdict)
		if _, err := a.db.Exec(`UPDATE companies SET score = ?, verdict = ?, model = ?, rated_at = ? WHERE key = ?`,
			score, string(js), model, nowUTC(), key); err != nil {
			failed[key] = err
		}
	}
	log.Printf("company: оцінено %d з %d одним запитом (%s)", len(toRate)-countIn(failed, toRate), len(toRate), model)
	return failed, model, nil
}

func countIn(m map[string]error, keys []string) int {
	n := 0
	for _, k := range keys {
		if m[k] != nil {
			n++
		}
	}
	return n
}

// enqueueCompanyRatings ставить у чергу оцінку компаній свіжих вакансій
// (стрічка «Нові» з фільтрами й «Обрані»), яких ще не оцінювали.
// Воркер черги сам збере їх у пакети по COMPANY_BATCH_SIZE.
func (a *App) enqueueCompanyRatings() int {
	if a.cfg.AIProvider == "" {
		return 0
	}
	vacs, err := a.newMatching(getSetting(a.db, "filters", defaultFilters()))
	if err != nil {
		log.Printf("company auto-rate: %v", err)
		return 0
	}
	if more, err := a.queryVacancies(`v.status = 'shortlist'`); err == nil {
		vacs = append(vacs, more...)
	}
	type pick struct {
		id  int64
		key string
	}
	var picks []pick
	seen := map[string]bool{}
	for _, v := range vacs {
		key := companyKey(v)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		// Уже оцінена (або без відгуків) — не чіпаємо; оновити можна кнопкою.
		var rated string
		if a.db.QueryRow(`SELECT rated_at FROM companies WHERE key = ?`, key).Scan(&rated) == nil && rated != "" {
			continue
		}
		// Уже в черзі або нещодавно не вдалося — не дублюємо й не зациклюємось.
		var cnt int
		a.db.QueryRow(`SELECT COUNT(*) FROM tailor_jobs WHERE kind = 'company' AND company_key = ?
			AND (status IN ('queued', 'running') OR finished_at >= ?)`, key,
			time.Now().UTC().Add(-24*time.Hour).Format("2006-01-02T15:04:05Z")).Scan(&cnt)
		if cnt > 0 {
			continue
		}
		picks = append(picks, pick{v.ID, key})
	}
	// Однією транзакцією: інакше воркер забере перші задачі, не дочекавшись решти, і пакет розпадеться.
	n := 0
	if len(picks) > 0 {
		tx, err := a.db.Begin()
		if err != nil {
			log.Printf("company auto-rate: %v", err)
			return 0
		}
		for _, p := range picks {
			if _, err := tx.Exec(`INSERT INTO tailor_jobs(vacancy_id, kind, company_key) VALUES(?, 'company', ?)`, p.id, p.key); err == nil {
				n++
			}
		}
		if err := tx.Commit(); err != nil {
			log.Printf("company auto-rate: %v", err)
			return 0
		}
	}
	if n > 0 {
		log.Printf("company auto-rate: у черзі %d компаній", n)
		a.tailorQ.Wake()
	}
	return n
}
