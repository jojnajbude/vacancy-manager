package main

import (
	"database/sql"
	"encoding/json"
	"strings"
)

// Filters — критерії пошуку (панель «Фільтр вакансій»).
// Парсери беруть з них спеціалізації, бекенд — усе інше, щоб зміна
// фільтра одразу перераховувала стрічку без повторного парсингу.
type Filters struct {
	Specializations []string `json:"specializations"`
	Levels          []string `json:"levels"` // junior | middle | senior
	Technologies    []string `json:"technologies"`
	WorkFormat      string   `json:"work_format"` // any | office | remote
	OfficeLocations []string `json:"office_locations"`
	RemoteCountries []string `json:"remote_countries"`
	ExcludeKeywords []string `json:"exclude_keywords"` // слова в назві, які ховають вакансію
}

func defaultFilters() Filters {
	return Filters{
		Specializations: []string{"frontend_fullstack"},
		Levels:          []string{"junior"},
		Technologies:    []string{},
		WorkFormat:      "any",
		OfficeLocations: []string{"Ukraine", "Kyiv"},
		RemoteCountries: []string{"Ukraine"},
		ExcludeKeywords: []string{},
	}
}

type Goals struct {
	DailyApplications int `json:"daily_applications"`
	DailyFollowups    int `json:"daily_followups"`
}

func defaultGoals() Goals { return Goals{DailyApplications: 8, DailyFollowups: 3} }

func getSetting[T any](db *sql.DB, key string, def T) T {
	var raw string
	if err := db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&raw); err != nil {
		return def
	}
	out := def
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return def
	}
	return out
}

func putSetting(db *sql.DB, key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = db.Exec(`INSERT INTO settings(key, value) VALUES(?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, string(b))
	return err
}

// Міста України: англійська й українська назви зводяться до одного ключа.
var ukrainianCities = map[string]string{
	"kyiv": "kyiv", "kiev": "kyiv", "київ": "kyiv",
	"lviv": "lviv", "львів": "lviv",
	"kharkiv": "kharkiv", "харків": "kharkiv",
	"odesa": "odesa", "odessa": "odesa", "одеса": "odesa",
	"dnipro": "dnipro", "дніпро": "dnipro",
	"zaporizhzhia": "zaporizhzhia", "запоріжжя": "zaporizhzhia",
	"vinnytsia": "vinnytsia", "вінниця": "vinnytsia",
	"ivano-frankivsk": "ivano-frankivsk", "івано-франківськ": "ivano-frankivsk",
	"ternopil": "ternopil", "тернопіль": "ternopil",
	"lutsk": "lutsk", "луцьк": "lutsk",
	"rivne": "rivne", "рівне": "rivne",
	"uzhhorod": "uzhhorod", "ужгород": "uzhhorod",
	"chernivtsi": "chernivtsi", "чернівці": "chernivtsi",
	"khmelnytskyi": "khmelnytskyi", "хмельницький": "khmelnytskyi",
	"zhytomyr": "zhytomyr", "житомир": "zhytomyr",
	"poltava": "poltava", "полтава": "poltava",
	"cherkasy": "cherkasy", "черкаси": "cherkasy",
	"chernihiv": "chernihiv", "чернігів": "chernihiv",
	"sumy": "sumy", "суми": "sumy",
	"mykolaiv": "mykolaiv", "миколаїв": "mykolaiv",
	"kherson": "kherson", "херсон": "kherson",
	"kropyvnytskyi": "kropyvnytskyi", "кропивницький": "kropyvnytskyi",
}

var countryAliases = map[string]string{
	"ukraine": "ukraine", "україна": "ukraine", "ua": "ukraine",
	// Регіони віддаленої роботи з нових джерел: "EU" — з Європи, "Worldwide" — звідки завгодно.
	"eu": "eu", "europe": "eu", "європа": "eu", "єс": "eu",
	"worldwide": "worldwide", "anywhere": "worldwide", "global": "worldwide", "будь-де": "worldwide",
	"poland": "poland", "польща": "poland", "polska": "poland",
}

func norm(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func cityKey(s string) string {
	n := norm(s)
	if k, ok := ukrainianCities[n]; ok {
		return k
	}
	return n
}

func countryKey(s string) string {
	n := norm(s)
	if k, ok := countryAliases[n]; ok {
		return k
	}
	return n
}

// matches перевіряє, чи вакансія проходить фільтри. Невідомі поля
// (рівень не визначено, місто не вказано) не відсікають вакансію:
// краще показати зайве, ніж пропустити потрібне.
func (f Filters) matches(v *Vacancy) bool {
	if len(f.Specializations) > 0 && v.Specialization != "" && !containsFold(f.Specializations, v.Specialization) {
		return false
	}
	if len(f.Levels) > 0 && v.Level != "" {
		// рівень може бути складеним: "junior/middle"
		hit := false
		for _, lvl := range strings.Split(v.Level, "/") {
			switch lvl {
			case "trainee":
				lvl = "junior"
			case "lead":
				lvl = "senior"
			}
			if containsFold(f.Levels, lvl) {
				hit = true
				break
			}
		}
		if !hit {
			return false
		}
	}
	title := norm(v.Title)
	for _, kw := range f.ExcludeKeywords {
		if kw = norm(kw); kw != "" && strings.Contains(title, kw) {
			return false
		}
	}
	if len(f.Technologies) > 0 {
		hay := norm(v.Title + " " + strings.Join(v.Skills, " ") + " " + v.Description)
		hit := false
		for _, t := range f.Technologies {
			if containsFold(v.Skills, t) || strings.Contains(hay, norm(t)) {
				hit = true
				break
			}
		}
		if !hit {
			return false
		}
	}
	if !v.Remote && !v.Office { // формат невідомий
		return true
	}
	officeOK := v.Office && f.officeMatch(v)
	remoteOK := v.Remote && f.remoteMatch(v)
	switch f.WorkFormat {
	case "office":
		return officeOK
	case "remote":
		return remoteOK
	default:
		return officeOK || remoteOK
	}
}

func (f Filters) officeMatch(v *Vacancy) bool {
	if len(f.OfficeLocations) == 0 {
		return true
	}
	if len(v.Cities) == 0 {
		// Офіс за кордоном без міста (нові джерела): порівнюємо країну.
		if v.Country == "" {
			return true
		}
		for _, loc := range f.OfficeLocations {
			if countryKey(loc) == countryKey(v.Country) {
				return true
			}
		}
		return false
	}
	vc := countryKey(v.Country)
	for _, loc := range f.OfficeLocations {
		lk := cityKey(loc)
		ck := countryKey(loc)
		for _, c := range v.Cities {
			ckey := cityKey(c)
			if ckey == lk {
				return true
			}
			if ck == "ukraine" {
				if _, ua := ukrainianCities[norm(c)]; ua {
					return true
				}
			}
		}
		if vc != "" && vc == ck {
			return true
		}
	}
	return false
}

func (f Filters) remoteMatch(v *Vacancy) bool {
	if len(f.RemoteCountries) == 0 || v.Country == "" {
		return true
	}
	vc := countryKey(v.Country)
	for _, c := range f.RemoteCountries {
		if countryKey(c) == vc {
			return true
		}
	}
	return false
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(strings.TrimSpace(x), strings.TrimSpace(s)) {
			return true
		}
	}
	return false
}
