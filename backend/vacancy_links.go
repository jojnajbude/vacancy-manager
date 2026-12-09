package main

import (
	"database/sql"
	"encoding/json"
	"strings"
)

// Одна вакансія може бути опублікована на кількох сайтах або кілька разів на одному
// (наприклад, Just Join IT дає окремий запис на кожне місто). На дошці вона одна,
// а всі інші публікації лежать у vacancy_links: так видно кожне джерело з посиланням
// і можна обрати найкращий канал для відгуку, не подаючись двічі.
const vacancyLinksSchema = `
CREATE TABLE IF NOT EXISTS vacancy_links (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	vacancy_id  INTEGER NOT NULL REFERENCES vacancies(id) ON DELETE CASCADE,
	source      TEXT NOT NULL,
	external_id TEXT NOT NULL,
	url         TEXT NOT NULL DEFAULT '',
	salary      TEXT NOT NULL DEFAULT '',
	found_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
	UNIQUE(source, external_id)
);
CREATE INDEX IF NOT EXISTS idx_vacancy_links_vacancy ON vacancy_links(vacancy_id);
CREATE INDEX IF NOT EXISTS idx_vacancies_company_title ON vacancies(lower(trim(company)), lower(trim(title)));
`

// VacancyLink — ще одна публікація тієї самої вакансії.
type VacancyLink struct {
	Source string `json:"source"`
	URL    string `json:"url"`
	Salary string `json:"salary"`
}

// findSameVacancy — вже відома вакансія з тією самою компанією й назвою за останні 60 днів
// (з будь-якого сайту, зокрема того самого). 0 — такої немає.
func findSameVacancy(q interface {
	QueryRow(string, ...any) *sql.Row
}, company, title string) int64 {
	if strings.TrimSpace(company) == "" {
		return 0
	}
	var id int64
	_ = q.QueryRow(`SELECT id FROM vacancies WHERE lower(trim(company)) = lower(trim(?)) AND lower(trim(title)) = lower(trim(?))
		AND found_at >= strftime('%Y-%m-%dT%H:%M:%SZ', 'now', '-60 days') ORDER BY id LIMIT 1`, company, title).Scan(&id)
	return id
}

// absorbInto дописує ще одну публікацію до вакансії: посилання, нові міста,
// зарплату (якщо в основної її немає) й формат роботи.
func absorbInto(tx *sql.Tx, vacancyID int64, source, externalID, url, salary string, cities []string, remote, office bool) error {
	if _, err := tx.Exec(`INSERT INTO vacancy_links(vacancy_id, source, external_id, url, salary) VALUES(?, ?, ?, ?, ?)
		ON CONFLICT(source, external_id) DO UPDATE SET url = excluded.url,
			salary = CASE WHEN excluded.salary <> '' THEN excluded.salary ELSE vacancy_links.salary END`,
		vacancyID, source, externalID, url, salary); err != nil {
		return err
	}
	var curCities string
	if err := tx.QueryRow(`SELECT cities FROM vacancies WHERE id = ?`, vacancyID).Scan(&curCities); err != nil {
		return err
	}
	var have []string
	_ = json.Unmarshal([]byte(curCities), &have)
	seen := map[string]bool{}
	for _, c := range have {
		seen[strings.ToLower(c)] = true
	}
	for _, c := range cities {
		if c != "" && !seen[strings.ToLower(c)] {
			seen[strings.ToLower(c)] = true
			have = append(have, c)
		}
	}
	merged, _ := json.Marshal(nonNil(have))
	_, err := tx.Exec(`UPDATE vacancies SET cities = ?,
			salary = CASE WHEN salary = '' THEN ? ELSE salary END,
			remote = MAX(remote, ?), office = MAX(office, ?)
		WHERE id = ?`, string(merged), salary, remote, office, vacancyID)
	return err
}

// mergeDuplicateVacancies зводить дублі, що вже лежать у базі (до появи vacancy_links),
// в одну вакансію. Основною стає та, з якою вже працювали (стадія, CV, нотатки),
// інакше — з DOU (від неї залежить оцінка компанії), інакше — найстаріша.
// Поглинаються лише незаймані дублі: стадія «Нова», без нотаток, зірочки, документів,
// контактів і задач. Якщо в групі кілька вакансій, з якими вже працювали, вони лишаються.
func mergeDuplicateVacancies(db *sql.DB) (int, error) {
	type row struct {
		id                      int64
		source, externalID, url string
		salary, cities          string
		remote, office, touched bool
		rank                    int
	}
	rows, err := db.Query(`SELECT v.id, v.source, v.external_id, v.url, v.salary, v.cities, v.remote, v.office,
			lower(trim(v.company)) || '|' || lower(trim(v.title)) AS k,
			(v.status <> 'new' OR v.notes <> '' OR v.starred = 1
				OR EXISTS(SELECT 1 FROM documents d WHERE d.vacancy_id = v.id)
				OR EXISTS(SELECT 1 FROM contacts c WHERE c.vacancy_id = v.id)
				OR EXISTS(SELECT 1 FROM tasks t WHERE t.vacancy_id = v.id)
				OR EXISTS(SELECT 1 FROM tailor_jobs j WHERE j.vacancy_id = v.id AND j.kind = 'tailor')) AS touched
		FROM vacancies v
		WHERE trim(v.company) <> '' AND (lower(trim(v.company)), lower(trim(v.title))) IN (
			SELECT lower(trim(company)), lower(trim(title)) FROM vacancies WHERE trim(company) <> ''
			GROUP BY 1, 2 HAVING COUNT(*) > 1)
		ORDER BY v.id`)
	if err != nil {
		return 0, err
	}
	groups := map[string][]*row{}
	var order []string
	for rows.Next() {
		r := &row{}
		var k string
		if err := rows.Scan(&r.id, &r.source, &r.externalID, &r.url, &r.salary, &r.cities, &r.remote, &r.office, &k, &r.touched); err != nil {
			rows.Close()
			return 0, err
		}
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}

	merged := 0
	for _, k := range order {
		g := groups[k]
		// Основна: з якою працювали > з DOU > найстаріша (g уже за id).
		best := g[0]
		score := func(r *row) int {
			s := 0
			if r.touched {
				s += 2
			}
			if r.source == "dou" {
				s++
			}
			return s
		}
		for _, r := range g[1:] {
			if score(r) > score(best) {
				best = r
			}
		}
		tx, err := db.Begin()
		if err != nil {
			return merged, err
		}
		for _, r := range g {
			if r == best || r.touched {
				continue
			}
			var cities []string
			_ = json.Unmarshal([]byte(r.cities), &cities)
			// Спершу видаляємо дубль (звільняє UNIQUE), потім дописуємо його як посилання.
			// Історію оцінок компанії переносимо на основну вакансію, щоб вона не зникла.
			if _, err := tx.Exec(`UPDATE tailor_jobs SET vacancy_id = ? WHERE vacancy_id = ?`, best.id, r.id); err != nil {
				tx.Rollback()
				return merged, err
			}
			if _, err := tx.Exec(`UPDATE vacancy_links SET vacancy_id = ? WHERE vacancy_id = ?`, best.id, r.id); err != nil {
				tx.Rollback()
				return merged, err
			}
			if _, err := tx.Exec(`DELETE FROM vacancies WHERE id = ?`, r.id); err != nil {
				tx.Rollback()
				return merged, err
			}
			if err := absorbInto(tx, best.id, r.source, r.externalID, r.url, r.salary, cities, r.remote, r.office); err != nil {
				tx.Rollback()
				return merged, err
			}
			merged++
		}
		if err := tx.Commit(); err != nil {
			return merged, err
		}
	}
	return merged, nil
}
