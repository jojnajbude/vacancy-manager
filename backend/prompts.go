package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Усі промпти агента — звичайні текстові файли в prompts/ (PROMPTS_DIR).
// Їх можна правити в адмінці («Налаштування» → «Промпти») або в редакторі;
// файл читається при кожному запиті, тож перезапуск не потрібен. Якщо файлу
// немає, діє стандартний текст з коду. У шаблонах підставляються {{змінні}}.

type promptDef struct {
	Key     string
	File    string
	Title   string
	Help    string
	Default string
	Vars    map[string]string // {{змінна}} → що в неї підставляється
	Need    []string          // що має лишитись у тексті, інакше відповідь не розібрати
}

var promptDefs = []promptDef{
	{
		Key: "tailor_system", File: "tailor.md", Title: "Агент CV: інструкції (system)",
		Help:    "Роль і правила агента, що адаптує CV і пише супровідні листи. Надсилається як system instruction з кожним запитом на адаптацію — і для однієї вакансії, і для пакета.",
		Default: defaultTailorSystem,
	},
	{
		Key: "tailor_task", File: "tailor-task.md", Title: "Агент CV: запит для однієї вакансії",
		Help:    "Текст запиту, коли адаптується одна вакансія. Відповідь ділиться на CV і лист за рядком ===COVER_LETTER===, тож він має лишитись у тексті.",
		Default: defaultTailorTask,
		Vars: map[string]string{
			"cv": "текст оригінального CV", "title": "назва вакансії", "company": "компанія",
			"vacancy": "опис вакансії", "letter_template": "шаблон супровідного листа (порожньо, якщо шаблону немає)",
			"cv_structure": "промпт «Структура CV»",
		},
		Need: []string{"{{cv}}", "{{vacancy}}", "===COVER_LETTER==="},
	},
	{
		Key: "tailor_batch", File: "tailor-batch.md", Title: "Агент CV: пакетний запит (кілька вакансій)",
		Help:    "Текст запиту, коли кілька вакансій з «Буду подаватися» адаптуються одним запитом. Відповідь ділиться на блоки за маркерами ===VACANCY <id>===, ===COVER_LETTER=== і ===END===, тож вони мають лишитись у тексті.",
		Default: defaultTailorBatch,
		Vars: map[string]string{
			"cv": "текст оригінального CV", "letter_template": "шаблон супровідного листа (порожньо, якщо шаблону немає)",
			"count": "кількість вакансій", "vacancies": "вакансії в тегах <vacancy id=\"…\">",
			"cv_structure": "промпт «Структура CV»",
		},
		Need: []string{"{{cv}}", "{{vacancies}}", "===VACANCY", "===COVER_LETTER===", "===END==="},
	},
	{
		Key: "cv_structure", File: "cv-structure.md", Title: "Структура CV",
		Help:    "Обов'язкова структура Markdown для кожного CV. З неї будується PDF у дві колонки: заголовки ## Summary, ## Experience, ## Skills тощо краще не перейменовувати, інакше розділи потраплять не в ту колонку.",
		Default: defaultCVStructure,
	},
	{
		Key: "cv_extract", File: "cv-extract.md", Title: "Форма CV: розбір тексту CV",
		Help:    "Запит для кнопки «Заповнити з тексту CV» на сторінці «Мої CV»: модель розкладає текст завантаженого CV на поля форми. Іде на модель оцінки компаній (Flash Lite), відповідь — JSON у вказаній формі; назви полів міняти не можна.",
		Default: defaultCVExtract,
		Vars:    map[string]string{"cv": "текст оригінального CV"},
		Need:    []string{"{{cv}}", "\"experience\"", "\"languages\""},
	},
	{
		Key: "company_system", File: "company.md", Title: "Оцінка компанії: інструкції (system)",
		Help:    "Як агент оцінює компанію як роботодавця за сторінкою і відгуками на DOU. Надсилається як system instruction з кожним запитом на оцінку.",
		Default: defaultCompanySystem,
	},
	{
		Key: "company_batch", File: "company-batch.md", Title: "Оцінка компанії: запит",
		Help:    "Текст запиту на оцінку (одна або пачка компаній). Відповідь — JSON-масив з полями key, score, summary, pros, cons, red_flags, confidence; якщо змінити назви полів, оцінку не вдасться прочитати.",
		Default: defaultCompanyBatch,
		Vars: map[string]string{
			"today": "сьогоднішня дата", "count": "кількість компаній",
			"companies": "дані компаній і відгуки в тегах <company key=\"…\">",
		},
		Need: []string{"{{companies}}", "\"key\"", "\"score\""},
	},
}

func promptDefByKey(key string) (promptDef, bool) {
	for _, d := range promptDefs {
		if d.Key == key {
			return d, true
		}
	}
	return promptDef{}, false
}

// prompt — поточний текст промпту: файл з prompts/ або стандартний текст.
func (a *App) prompt(key string) string {
	d, ok := promptDefByKey(key)
	if !ok {
		panic("unknown prompt " + key)
	}
	text, _ := a.promptFile(d)
	return text
}

// promptFile повертає текст і чи він відрізняється від стандартного.
func (a *App) promptFile(d promptDef) (string, bool) {
	b, err := os.ReadFile(filepath.Join(a.cfg.PromptsDir, d.File))
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("prompts: не вдалося прочитати %s: %v", d.File, err)
		}
		return d.Default, false
	}
	if strings.TrimSpace(string(b)) == "" {
		return d.Default, false
	}
	return string(b), strings.TrimSpace(string(b)) != strings.TrimSpace(d.Default)
}

var promptVarRe = regexp.MustCompile(`\{\{\s*(\w+)\s*\}\}`)

// fillPrompt підставляє {{змінні}}; невідомі лишаються як є.
func fillPrompt(tpl string, vars map[string]string) string {
	return promptVarRe.ReplaceAllStringFunc(tpl, func(m string) string {
		name := promptVarRe.FindStringSubmatch(m)[1]
		if v, ok := vars[name]; ok {
			return v
		}
		return m
	})
}

// checkPrompt перевіряє, що в тексті лишилось усе, без чого відповідь не розібрати.
func checkPrompt(d promptDef, text string) error {
	if strings.TrimSpace(text) == "" {
		return errors.New("промпт порожній")
	}
	var miss []string
	for _, n := range d.Need {
		if !strings.Contains(strings.ReplaceAll(text, "{{ ", "{{"), n) {
			miss = append(miss, n)
		}
	}
	if len(miss) > 0 {
		return fmt.Errorf("у тексті бракує: %s — без цього програма не зможе розібрати відповідь моделі", strings.Join(miss, ", "))
	}
	for _, m := range promptVarRe.FindAllStringSubmatch(text, -1) {
		if _, ok := d.Vars[m[1]]; !ok {
			return fmt.Errorf("невідома змінна {{%s}}", m[1])
		}
	}
	return nil
}

// Правило CLAUDE.md: усі CV і листи — лише англійською. Цей рядок додається
// до кожного запиту на адаптацію в коді, тож його не прибрати редагуванням промптів.
const englishOnlyRule = "\n\nMANDATORY: write every CV and every cover letter in English only, even if the CV or the vacancy is in another language."

// ---------- HTTP ----------

type PromptInfo struct {
	Key     string            `json:"key"`
	File    string            `json:"file"`
	Title   string            `json:"title"`
	Help    string            `json:"help"`
	Vars    map[string]string `json:"vars"`
	Content string            `json:"content"`
	Default string            `json:"default"`
	Custom  bool              `json:"custom"`
}

func (a *App) promptInfo(d promptDef) PromptInfo {
	text, custom := a.promptFile(d)
	vars := d.Vars
	if vars == nil {
		vars = map[string]string{}
	}
	return PromptInfo{d.Key, d.File, d.Title, d.Help, vars, text, d.Default, custom}
}

// GET /api/prompts
func (a *App) handlePrompts(w http.ResponseWriter, r *http.Request) {
	out := []PromptInfo{}
	for _, d := range promptDefs {
		out = append(out, a.promptInfo(d))
	}
	writeJSON(w, out)
}

// PUT /api/prompts/{key} {content}
func (a *App) handleSavePrompt(w http.ResponseWriter, r *http.Request) {
	d, ok := promptDefByKey(r.PathValue("key"))
	if !ok {
		httpError(w, errNotFound)
		return
	}
	var in struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		badRequest(w, err.Error())
		return
	}
	text := strings.ReplaceAll(in.Content, "\r\n", "\n")
	if err := checkPrompt(d, text); err != nil {
		badRequest(w, err.Error())
		return
	}
	if err := os.MkdirAll(a.cfg.PromptsDir, 0o755); err != nil {
		httpError(w, err)
		return
	}
	if err := os.WriteFile(filepath.Join(a.cfg.PromptsDir, d.File), []byte(strings.TrimRight(text, "\n")+"\n"), 0o644); err != nil {
		httpError(w, err)
		return
	}
	writeJSON(w, a.promptInfo(d))
}

// DELETE /api/prompts/{key} — повернути стандартний текст (файл видаляється).
func (a *App) handleResetPrompt(w http.ResponseWriter, r *http.Request) {
	d, ok := promptDefByKey(r.PathValue("key"))
	if !ok {
		httpError(w, errNotFound)
		return
	}
	if err := os.Remove(filepath.Join(a.cfg.PromptsDir, d.File)); err != nil && !os.IsNotExist(err) {
		httpError(w, err)
		return
	}
	writeJSON(w, a.promptInfo(d))
}

// ---------- Стандартні тексти ----------

const defaultTailorSystem = `You are an expert tech recruiter and resume writer for the Ukrainian IT market.
You adapt a candidate's original CV to a specific vacancy so it passes ATS and recruiter screening.

## Rules for the CV
- Never invent experience, employers, dates, degrees or skills the candidate does not have.
- Reorder, rephrase and emphasise what is relevant; mirror the vacancy's keywords where they are true for the candidate.
- Write the CV in English only, whatever the language of the original CV or the vacancy (translate if needed).
- Output Markdown only.
- The job title line under the name is generic, never the vacancy title: write "Senior Full Stack Developer" for senior or lead vacancies and "Full Stack Developer" for any other level. Never put technologies or a stack in it (no "Node.js", "Go", "React", "+"), and never write "Middle", "Strong Middle", "Junior", "Trainee" or "Lead". Job titles inside Experience stay as in the original CV.
- Language levels: copy every language and its level exactly as the original CV gives them (for example "- **English:** C1"); never raise, lower or rephrase a level, and never add a language the CV does not list. If the cover letter mentions a language level, it is the same level.

## Rules for the cover letter
- Write in English only, whatever the language of the vacancy.
- 120–180 words.
- Address the specific company and role; mention 2–3 concrete matches between the CV and the vacancy.
- If a cover letter template is provided, follow its style and structure.`

const defaultTailorTask = `ORIGINAL CV:
<cv>
{{cv}}
</cv>

VACANCY: {{title}} at {{company}}
<vacancy>
{{vacancy}}
</vacancy>

{{letter_template}}

Write both sections in English only, even if the CV or the vacancy is in another language.
Return exactly two sections separated by a line containing only "===COVER_LETTER===":
1. The full adapted CV in Markdown, in exactly this structure (it is turned into a two-column PDF):

{{cv_structure}}

2. A cover letter for this vacancy.`

const defaultTailorBatch = `ORIGINAL CV:
<cv>
{{cv}}
</cv>

{{letter_template}}

Adapt the CV and write a cover letter for EACH of the {{count}} vacancies below. Treat every vacancy independently:
mirror that vacancy's own keywords and requirements, never mix details between vacancies.

{{vacancies}}

Write everything in English only, even if the CV or a vacancy is in another language.
For every vacancy, in the order given, return exactly this block (the markers must be on their own lines):

===VACANCY <id>===
<the full adapted CV in Markdown>
===COVER_LETTER===
<the cover letter for this vacancy>
===END===

where <id> is the vacancy id from its <vacancy id="..."> tag. Return all {{count}} blocks and nothing outside them.

Each CV must follow exactly this structure (it is turned into a two-column PDF):

{{cv_structure}}`

const defaultCVStructure = `# Full Name
Senior Full Stack Developer (or Full Stack Developer; generic, no stack, never Middle/Junior)
City, Country | +phone | email | [LinkedIn](https://full-url) | [GitHub](https://full-url)

## Summary
3-4 sentences.

## Experience
### Job Title — Company
*City, Country | MM/YYYY – MM/YYYY or Present*
- achievement or responsibility
- ...

## Projects
(only if the original CV has projects; same format as Experience)

## Skills
- **Group:** skill, skill, skill

## Education
### Degree — Institution
*City | YYYY – YYYY*

## Certifications
(only if present in the original CV)

## Languages
- **Language:** level (exactly as in the original CV)

Rules for the structure: use these English headings exactly; omit a section only if the original CV has nothing for it;
put every contact from the original CV on the contact line; write every link as a Markdown link with the full URL
(https://...), never as a bare word like "LinkedIn"; no horizontal rules, no photos, no tables.`

const defaultCompanySystem = `You are an experienced IT career advisor in Ukraine. You assess a company as an employer
for a software engineer, based only on the company page and employee reviews from DOU.ua.

How to judge:
- Weigh recent reviews (last 2 years) much more than old ones; archived reviews matter little.
- Look for recurring themes across several reviews, not single opinions: management, salary
  reviews and payment on time, overtime, layoffs, project stability, bench, processes, growth,
  attitude to people, war-time support.
- Be sceptical of bursts of short, generic, glowing reviews posted close together, or written
  by HR/recruiters — they may be solicited. Detailed negative reviews with many supports weigh more.
- A company that replies to criticism constructively is a small plus; copy-paste replies are not.
- Few or no reviews means low confidence, not a bad company: then stay close to 5–6 and say so.
- Never invent facts that are not in the data.

Scale (0–10): 0–3 avoid, 4–5 risky, 6–7 decent, 8–9 strong employer, 10 exceptional.

Write the summary, pros, cons and red flags in Ukrainian, short and concrete.`

const defaultCompanyBatch = `Today: {{today}}
Assess each of the {{count}} companies below as an employer, independently of each other.

{{companies}}

Return ONLY a JSON array, no markdown, with one object per company, in the same order:
[{"key": "<the key from the company tag>", "score": number 0-10 with one decimal, "summary": "2-3 sentences",
  "pros": ["..."], "cons": ["..."], "red_flags": ["..."], "confidence": "low" | "medium" | "high"}]
pros/cons: up to 5 items each; red_flags: only serious recurring problems, may be empty.`
