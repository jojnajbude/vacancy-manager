package main

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Пакетна адаптація: кілька вакансій — один запит до моделі. У безкоштовного
// Gemini мало запитів на день, але великий контекст, тож оригінальне CV
// передаємо один раз, а у відповідь отримуємо CV і лист під кожну вакансію.

const tailorBatchPrompt = `ORIGINAL CV:
<cv>
%s
</cv>

%s

Adapt the CV and write a cover letter for EACH of the %d vacancies below. Treat every vacancy independently:
mirror that vacancy's own keywords and requirements, never mix details between vacancies.

%s

Write everything in English only, even if the CV or a vacancy is in another language.
For every vacancy, in the order given, return exactly this block (the markers must be on their own lines):

===VACANCY <id>===
<the full adapted CV in Markdown>
===COVER_LETTER===
<the cover letter for this vacancy>
===END===

where <id> is the vacancy id from its <vacancy id="..."> tag. Return all %d blocks and nothing outside them.

Each CV must follow exactly this structure (it is turned into a two-column PDF):
` + cvStructure

// batchResult — CV і лист однієї вакансії з пакетної відповіді.
type batchResult struct{ CV, Letter string }

var batchBlockRe = regexp.MustCompile(`(?m)^\s*===\s*VACANCY\s+(\d+)\s*===\s*$`)

// parseTailorBatch ділить відповідь моделі на блоки за id вакансій.
func parseTailorBatch(text string) map[int64]batchResult {
	out := map[int64]batchResult{}
	locs := batchBlockRe.FindAllStringSubmatchIndex(text, -1)
	for i, loc := range locs {
		id, _ := strconv.ParseInt(text[loc[2]:loc[3]], 10, 64)
		end := len(text)
		if i+1 < len(locs) {
			end = locs[i+1][0]
		}
		body := text[loc[1]:end]
		if j := strings.LastIndex(body, "===END==="); j >= 0 {
			body = body[:j]
		}
		cv, letter, _ := strings.Cut(body, "===COVER_LETTER===")
		cv, letter = strings.TrimSpace(cv), strings.TrimSpace(letter)
		if id > 0 && cv != "" {
			out[id] = batchResult{CV: cv, Letter: letter}
		}
	}
	return out
}

// tailorBatch пише CV і листи під кілька вакансій одним запитом і зберігає їх.
// Повертає документи по кожній вакансії; вакансія, якої немає у відповіді, отримує помилку.
func (a *App) tailorBatch(ctx context.Context, ids []int64) (map[int64][2]int64, map[int64]error, string, error) {
	if len(ids) == 1 {
		cv, letter, model, err := a.tailorVacancy(ctx, ids[0])
		if err != nil {
			return nil, nil, "", err
		}
		return map[int64][2]int64{ids[0]: {cv, letter}}, nil, model, nil
	}
	if msg := a.tailorPrecheck(); msg != "" {
		return nil, nil, "", errors.New(msg)
	}
	cvs, err := a.listDocuments(`kind = 'cv' AND original = 1`)
	if err != nil {
		return nil, nil, "", err
	}
	vacs := map[int64]*Vacancy{}
	failed := map[int64]error{}
	var sb strings.Builder
	for _, id := range ids {
		v, err := a.getVacancy(id)
		if err != nil {
			failed[id] = err
			continue
		}
		vacs[id] = v
		fmt.Fprintf(&sb, "<vacancy id=\"%d\">\nTITLE: %s\nCOMPANY: %s\n%s\n</vacancy>\n\n", id, v.Title, v.Company, stripHTML(v.Description))
	}
	if len(vacs) == 0 {
		return nil, failed, "", errors.New("вакансії не знайдено")
	}
	prompt := fmt.Sprintf(tailorBatchPrompt, cvs[0].Content, a.letterTemplatePrompt(), len(vacs), sb.String(), len(vacs))

	// ~1.5 тис. токенів на CV з листом плюс запас на «думання».
	text, model, err := a.callChain(ctx, a.cfg.aiChain(), a.tailorInstructions(), prompt, min(65536, 8192+len(vacs)*3000))
	if err != nil {
		return nil, failed, "", err
	}
	parsed := parseTailorBatch(text)
	done := map[int64][2]int64{}
	for id, v := range vacs {
		r, ok := parsed[id]
		if !ok {
			failed[id] = errors.New("модель не повернула CV для цієї вакансії в пакеті — спробуй ще раз")
			continue
		}
		cvID, letterID, err := a.saveTailored(v, r.CV, r.Letter, model)
		if err != nil {
			failed[id] = err
			continue
		}
		done[id] = [2]int64{cvID, letterID}
	}
	return done, failed, model, nil
}
