package main

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Статуси вакансії. Перші три — стрічка (ще не подався), решта — канбан.
const (
	StatusNew           = "new"
	StatusNotInterested = "not_interested"
	StatusShortlist     = "shortlist" // «Буду подаватися»: збираюсь податись, CV ще адаптується (ще не подався)
	StatusApplied       = "applied"
	StatusFollowup      = "followup"
	StatusTest          = "test"
	StatusInterview     = "interview"
	StatusRejected      = "rejected"
	StatusOffer         = "offer"
	StatusArchive       = "archive"
)

var validStatuses = map[string]bool{
	StatusNew: true, StatusNotInterested: true, StatusShortlist: true, StatusApplied: true, StatusFollowup: true,
	StatusTest: true, StatusInterview: true, StatusRejected: true, StatusOffer: true, StatusArchive: true,
}

const schema = `
CREATE TABLE IF NOT EXISTS vacancies (
	id              INTEGER PRIMARY KEY AUTOINCREMENT,
	source          TEXT NOT NULL,              -- djinni | dou | manual
	external_id     TEXT NOT NULL,
	url             TEXT NOT NULL DEFAULT '',
	title           TEXT NOT NULL,
	company         TEXT NOT NULL DEFAULT '',
	specialization  TEXT NOT NULL DEFAULT '',
	level           TEXT NOT NULL DEFAULT '',   -- trainee|junior|middle|senior|lead|''
	remote          INTEGER NOT NULL DEFAULT 0,
	office          INTEGER NOT NULL DEFAULT 0,
	cities          TEXT NOT NULL DEFAULT '[]', -- JSON array
	country         TEXT NOT NULL DEFAULT '',
	salary          TEXT NOT NULL DEFAULT '',
	skills          TEXT NOT NULL DEFAULT '[]', -- JSON array
	description     TEXT NOT NULL DEFAULT '',   -- HTML
	experience      TEXT NOT NULL DEFAULT '',
	english         TEXT NOT NULL DEFAULT '',
	published_at    TEXT NOT NULL DEFAULT '',
	found_at        TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
	status          TEXT NOT NULL DEFAULT 'new',
	starred         INTEGER NOT NULL DEFAULT 0,
	manual          INTEGER NOT NULL DEFAULT 0,
	notes           TEXT NOT NULL DEFAULT '',
	resume_id       INTEGER REFERENCES documents(id) ON DELETE SET NULL,
	cover_letter_id INTEGER REFERENCES documents(id) ON DELETE SET NULL,
	applied_at      TEXT NOT NULL DEFAULT '',
	updated_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
	UNIQUE(source, external_id)
);
CREATE INDEX IF NOT EXISTS idx_vacancies_status ON vacancies(status);

CREATE TABLE IF NOT EXISTS status_history (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	vacancy_id  INTEGER NOT NULL REFERENCES vacancies(id) ON DELETE CASCADE,
	from_status TEXT NOT NULL,
	to_status   TEXT NOT NULL,
	at          TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);

CREATE TABLE IF NOT EXISTS contacts (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	vacancy_id INTEGER NOT NULL REFERENCES vacancies(id) ON DELETE CASCADE,
	name       TEXT NOT NULL DEFAULT '',
	role       TEXT NOT NULL DEFAULT '',
	email      TEXT NOT NULL DEFAULT '',
	telegram   TEXT NOT NULL DEFAULT '',
	linkedin   TEXT NOT NULL DEFAULT '',
	phone      TEXT NOT NULL DEFAULT '',
	notes      TEXT NOT NULL DEFAULT ''
);

-- CV і супровідні листи. original=1 — оригінальне CV, еталон для агента.
-- vacancy_id заповнений — версія, адаптована під конкретну вакансію.
CREATE TABLE IF NOT EXISTS documents (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	kind       TEXT NOT NULL,                -- cv | cover_letter
	title      TEXT NOT NULL,
	filename   TEXT NOT NULL DEFAULT '',     -- файл у data/uploads, якщо є
	mime       TEXT NOT NULL DEFAULT '',
	content    TEXT NOT NULL DEFAULT '',     -- текст (для агента і шаблонів)
	original   INTEGER NOT NULL DEFAULT 0,
	vacancy_id INTEGER REFERENCES vacancies(id) ON DELETE CASCADE,
	created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);

CREATE TABLE IF NOT EXISTS tasks (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	title      TEXT NOT NULL,
	due_date   TEXT NOT NULL DEFAULT '',     -- YYYY-MM-DD
	done       INTEGER NOT NULL DEFAULT 0,
	vacancy_id INTEGER REFERENCES vacancies(id) ON DELETE CASCADE,
	created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
);

CREATE TABLE IF NOT EXISTS settings (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS parser_runs (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	started_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now')),
	finished_at TEXT NOT NULL DEFAULT '',
	trigger     TEXT NOT NULL DEFAULT 'schedule',
	ok          INTEGER NOT NULL DEFAULT 0,
	found       INTEGER NOT NULL DEFAULT 0,
	inserted    INTEGER NOT NULL DEFAULT 0,
	log         TEXT NOT NULL DEFAULT ''
);
`

func openDB(dataDir string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Join(dataDir, "uploads"), 0o755); err != nil {
		return nil, err
	}
	dsn := fmt.Sprintf("file:%s?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)",
		filepath.Join(dataDir, "vacancies.db"))
	db, err := sql.Open(sqliteDriverName, dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite: один писач — без "database is locked"
	if _, err := db.Exec(schema + vacancyLinksSchema + followupSchema); err != nil {
		return nil, fmt.Errorf("schema: %w", err)
	}
	// Підсумок запуску по джерелах (JSON) — з'явився разом із новими сайтами.
	if _, err := db.Exec(`ALTER TABLE parser_runs ADD COLUMN sources TEXT NOT NULL DEFAULT '{}'`); err != nil &&
		!strings.Contains(err.Error(), "duplicate column") {
		return nil, fmt.Errorf("migrate parser_runs: %w", err)
	}
	// Коли автоматичний пошук рекрутерів нікого не знайшов (порожньо — не шукали або знайшов).
	if _, err := db.Exec(`ALTER TABLE vacancies ADD COLUMN recruiters_not_found TEXT NOT NULL DEFAULT ''`); err != nil &&
		!strings.Contains(err.Error(), "duplicate column") {
		return nil, fmt.Errorf("migrate vacancies: %w", err)
	}
	return db, nil
}
