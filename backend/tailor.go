package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Агент адаптації: бере оригінальне CV і опис вакансії, повертає
// резюме під вакансію (щоб пройти первинну фільтрацію) і супровідний лист.
// Працює, якщо в .env задано GEMINI_API_KEY або ANTHROPIC_API_KEY (див. AI_PROVIDER).

// Інструкції агента («скіл») лежать у prompts/tailor.md і читаються при кожному
// запиті, тож їх можна редагувати без перезапуску. Якщо файлу немає, діє цей запасний текст.
const defaultTailorInstructions = `You are an expert tech recruiter and resume writer for the Ukrainian IT market.
You adapt a candidate's original CV to a specific vacancy so it passes ATS and recruiter screening.
Rules:
- Never invent experience, employers, dates, degrees or skills the candidate does not have.
- Reorder, rephrase and emphasise what is relevant; mirror the vacancy's keywords where they are true for the candidate.
- Write the CV and the cover letter in English only, whatever the language of the original CV or the vacancy.
- Output Markdown only.
- The cover letter is 120-180 words.`

// Формат відповіді фіксований у коді: від нього залежить, як відповідь ділиться на CV і лист.
const tailorUserPrompt = `ORIGINAL CV:
<cv>
%s
</cv>

VACANCY: %s at %s
<vacancy>
%s
</vacancy>

%s

Write both sections in English only, even if the CV or the vacancy is in another language.
Return exactly two sections separated by a line containing only "===COVER_LETTER===":
1. The full adapted CV in Markdown, in exactly this structure (it is turned into a two-column PDF):
` + cvStructure + `
2. A cover letter for this vacancy.`

// cvStructure — обов'язкова структура CV: з неї фронтенд верстає PDF у дві колонки.
const cvStructure = `
# Full Name
Target job title for this vacancy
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
- **Language:** level

Rules for the structure: use these English headings exactly; omit a section only if the original CV has nothing for it;
put every contact from the original CV on the contact line; write every link as a Markdown link with the full URL
(https://...), never as a bare word like "LinkedIn"; no horizontal rules, no photos, no tables.`

func (a *App) tailorInstructions() string {
	b, err := os.ReadFile(filepath.Join(a.cfg.PromptsDir, "tailor.md"))
	if err != nil || strings.TrimSpace(string(b)) == "" {
		if err != nil && !os.IsNotExist(err) {
			log.Printf("tailor: не вдалося прочитати prompts/tailor.md: %v", err)
		}
		return defaultTailorInstructions
	}
	return string(b)
}

var tagRe = regexp.MustCompile(`<[^>]+>`)

func stripHTML(s string) string {
	s = strings.NewReplacer("<br>", "\n", "<br/>", "\n", "<br />", "\n", "</p>", "\n", "</li>", "\n").Replace(s)
	s = tagRe.ReplaceAllString(s, "")
	s = strings.NewReplacer("&nbsp;", " ", "&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&#39;", "'").Replace(s)
	return strings.TrimSpace(s)
}

// tailorPrecheck — чи можна взагалі адаптувати: агент увімкнений і є оригінальне CV з текстом.
func (a *App) tailorPrecheck() string {
	if a.cfg.AIProvider == "" {
		return "Агент вимкнений: додай GEMINI_API_KEY у файл .env і перезапусти бекенд"
	}
	cvs, err := a.listDocuments(`kind = 'cv' AND original = 1`)
	if err != nil || len(cvs) == 0 || strings.TrimSpace(cvs[0].Content) == "" {
		return "Спершу завантаж оригінальне CV і перевір, що в ньому є текст (сторінка «Мої CV»)"
	}
	return ""
}

// tailorVacancy пише CV і лист під вакансію й зберігає їх як документи.
// Повертає id створених документів (лист може бути 0) і модель, що відповіла.
func (a *App) tailorVacancy(ctx context.Context, id int64) (cvID, letterID int64, model string, err error) {
	if msg := a.tailorPrecheck(); msg != "" {
		return 0, 0, "", errors.New(msg)
	}
	v, err := a.getVacancy(id)
	if err != nil {
		return 0, 0, "", err
	}
	cvs, err := a.listDocuments(`kind = 'cv' AND original = 1`)
	if err != nil {
		return 0, 0, "", err
	}
	prompt := fmt.Sprintf(tailorUserPrompt, cvs[0].Content, v.Title, v.Company, stripHTML(v.Description), a.letterTemplatePrompt())

	text, model, err := a.callAI(ctx, a.tailorInstructions(), prompt)
	if err != nil {
		return 0, 0, "", err
	}
	cvText, letter, _ := strings.Cut(text, "===COVER_LETTER===")
	cvText, letter = strings.TrimSpace(cvText), strings.TrimSpace(letter)

	cvID, letterID, err = a.saveTailored(v, cvText, letter, model)
	return cvID, letterID, model, err
}

// saveTailored зберігає CV і лист вакансії як документи.
func (a *App) saveTailored(v *Vacancy, cvText, letter, model string) (cvID, letterID int64, err error) {
	label := strings.TrimSpace(v.Company + " — " + v.Title)
	if model != a.cfg.aiModel() {
		label += " (" + model + ")" // написала запасна модель
	}
	res, err := a.db.Exec(`INSERT INTO documents(kind, title, content, vacancy_id) VALUES('cv', ?, ?, ?)`, "CV: "+label, cvText, v.ID)
	if err != nil {
		return 0, 0, err
	}
	cvID, _ = res.LastInsertId()
	if letter != "" {
		res, err = a.db.Exec(`INSERT INTO documents(kind, title, content, vacancy_id) VALUES('cover_letter', ?, ?, ?)`, "Лист: "+label, letter, v.ID)
		if err == nil {
			letterID, _ = res.LastInsertId()
		}
	}
	return cvID, letterID, nil
}

// letterTemplatePrompt — перший шаблон супровідного листа як зразок стилю.
func (a *App) letterTemplatePrompt() string {
	if letters, _ := a.listDocuments(`kind = 'cover_letter' AND vacancy_id IS NULL`); len(letters) > 0 {
		return "Use this cover letter template as the base style:\n<template>\n" + letters[0].Content + "\n</template>"
	}
	return ""
}

// callAI іде ланцюжком a.cfg.aiChain(): основна модель, далі запасні
// (інші моделі Gemini, Claude), доки якась не відповість.
// Повертає текст і назву моделі, що відповіла.
func (a *App) callAI(ctx context.Context, system, user string) (string, string, error) {
	return a.callChain(ctx, a.cfg.aiChain(), system, user, 16384)
}

// callChain — те саме для довільного ланцюжка моделей і ліміту вихідних токенів.
func (a *App) callChain(ctx context.Context, chain []aiStep, system, user string, maxTokens int) (string, string, error) {
	if len(chain) == 0 {
		return "", "", errors.New("Агент вимкнений: додай GEMINI_API_KEY у файл .env і перезапусти бекенд")
	}
	var errs []string
	for i, step := range chain {
		last := i == len(chain)-1
		var text string
		var err error
		if step.Provider == "gemini" {
			text, err = a.callGemini(ctx, step.Model, system, user, last, maxTokens)
		} else {
			text, err = a.callClaude(ctx, system, user, maxTokens)
		}
		if err == nil {
			if i > 0 {
				log.Printf("tailor: відповів запасний %s", step.Model)
			}
			return text, step.Model, nil
		}
		errs = append(errs, step.Model+": "+err.Error())
		if ctx.Err() != nil {
			break
		}
		if !last {
			log.Printf("tailor: %s не відповів (%v), пробую %s", step.Model, err, chain[i+1].Model)
		}
	}
	return "", "", fmt.Errorf("жодна модель не відповіла. %s", strings.Join(errs, "; "))
}

// callGemini — Gemini API generateContent (ключ з https://aistudio.google.com/apikey).
// last — це остання модель у ланцюжку: тоді чекаємо довше, бо далі пробувати нічого.
func (a *App) callGemini(ctx context.Context, model, system, user string, last bool, maxTokens int) (string, error) {
	body, _ := json.Marshal(map[string]any{
		"systemInstruction": map[string]any{"parts": []map[string]string{{"text": system}}},
		"contents": []map[string]any{
			{"role": "user", "parts": []map[string]string{{"text": user}}},
		},
		// У Gemini «думання» теж витрачає вихідні токени, тому запас більший, ніж у Claude.
		"generationConfig": map[string]any{"maxOutputTokens": maxTokens},
	})
	url := "https://generativelanguage.googleapis.com/v1beta/models/" + model + ":generateContent"
	// 503 (модель перевантажена) зазвичай минає за кілька секунд — пробуємо ще.
	// 429 (вичерпано ліміт) повторювати сенсу мало: одразу переходимо до наступної моделі.
	attempts, attempts429 := 2, 1
	if last {
		attempts, attempts429 = 4, 4
	}
	var raw []byte
	for attempt, wait := 1, 3*time.Second; ; attempt, wait = attempt+1, wait*2 {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
		if err != nil {
			return "", err
		}
		req.Header.Set("x-goog-api-key", a.cfg.GeminiKey)
		req.Header.Set("content-type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return "", err
		}
		raw, _ = io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			break
		}
		switch {
		case resp.StatusCode == http.StatusTooManyRequests && attempt >= attempts429:
			return "", fmt.Errorf("вичерпано ліміт (429): %s", shortErr(raw))
		case resp.StatusCode == http.StatusServiceUnavailable && attempt >= attempts:
			return "", fmt.Errorf("модель перевантажена (503): %s", shortErr(raw))
		case resp.StatusCode != http.StatusTooManyRequests && resp.StatusCode != http.StatusServiceUnavailable:
			return "", fmt.Errorf("Gemini API %d: %s", resp.StatusCode, shortErr(raw))
		}
		log.Printf("tailor: Gemini %d, повтор через %s", resp.StatusCode, wait)
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(wait):
		}
	}
	var out struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text    string `json:"text"`
					Thought bool   `json:"thought"`
				} `json:"parts"`
			} `json:"content"`
			FinishReason string `json:"finishReason"`
		} `json:"candidates"`
		PromptFeedback struct {
			BlockReason string `json:"blockReason"`
		} `json:"promptFeedback"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", err
	}
	if len(out.Candidates) == 0 {
		return "", fmt.Errorf("Gemini не відповів (blockReason: %s)", out.PromptFeedback.BlockReason)
	}
	c := out.Candidates[0]
	var sb strings.Builder
	for _, p := range c.Content.Parts {
		if !p.Thought {
			sb.WriteString(p.Text)
		}
	}
	text := strings.TrimSpace(sb.String())
	if text == "" {
		return "", fmt.Errorf("Gemini повернув порожню відповідь (finishReason: %s)", c.FinishReason)
	}
	if c.FinishReason == "MAX_TOKENS" {
		return "", fmt.Errorf("Gemini обрізав відповідь (MAX_TOKENS): CV задовге або модель забагато «думала»")
	}
	return text, nil
}

// shortErr дістає з JSON-помилки Google лише повідомлення.
func shortErr(raw []byte) string {
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &e) == nil && e.Error.Message != "" {
		return e.Error.Message
	}
	if len(raw) > 300 {
		raw = raw[:300]
	}
	return string(raw)
}

func (a *App) callClaude(ctx context.Context, system, user string, maxTokens int) (string, error) {
	if maxTokens > 32000 {
		maxTokens = 32000
	}
	body, _ := json.Marshal(map[string]any{
		"model":      a.cfg.AnthropicModel,
		"max_tokens": maxTokens,
		"system":     system,
		"messages":   []map[string]string{{"role": "user", "content": user}},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.anthropic.com/v1/messages", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("x-api-key", a.cfg.AnthropicKey)
	req.Header.Set("anthropic-version", "2023-06-01")
	req.Header.Set("content-type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Claude API %d: %s", resp.StatusCode, string(raw))
	}
	var out struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", err
	}
	var sb strings.Builder
	for _, c := range out.Content {
		if c.Type == "text" {
			sb.WriteString(c.Text)
		}
	}
	return sb.String(), nil
}
