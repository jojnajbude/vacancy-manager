package main

import (
	"fmt"
	"regexp"
	"strings"
)

// Перевірка адаптованого CV проти оригіналу. Нічого не виправляє, лише повертає
// список того, що варто перевірити очима перед відправкою:
//   - у рядку «Technologies:» роботи є технологія, якої в цій роботі в оригіналі немає;
//   - пункт роботи згадує технологію з CV, якої в цій роботі в оригіналі немає;
//   - у назві посади є Shopify, а в пунктах цієї роботи його немає.

type cvJob struct {
	heading string // "Title — Company"
	company string
	tech    []string
	bullets []string
	text    string // уся секція роботи, для пошуку фактів
}

var (
	reCvHeading = regexp.MustCompile(`(?m)^## +(.+)$`)
	reCvParens  = regexp.MustCompile(`\([^)]*\)`)
	reCvWord    = regexp.MustCompile(`[a-z0-9+#]+`)
)

// cvSection повертає текст секції "## name" (без заголовка) або "".
func cvSection(md, name string) string {
	locs := reCvHeading.FindAllStringSubmatchIndex(md, -1)
	for i, l := range locs {
		if !strings.EqualFold(strings.TrimSpace(md[l[2]:l[3]]), name) {
			continue
		}
		end := len(md)
		if i+1 < len(locs) {
			end = locs[i+1][0]
		}
		return md[l[1]:end]
	}
	return ""
}

func parseCvJobs(md string) []cvJob {
	var jobs []cvJob
	var cur *cvJob
	for _, line := range strings.Split(cvSection(md, "Experience"), "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "### ") {
			jobs = append(jobs, cvJob{heading: strings.TrimSpace(t[4:])})
			cur = &jobs[len(jobs)-1]
			if i := strings.LastIndex(cur.heading, " — "); i >= 0 {
				cur.company = strings.TrimSpace(cur.heading[i+len(" — "):])
			} else {
				cur.company = cur.heading
			}
			cur.text = cur.heading
			continue
		}
		if cur == nil || t == "" {
			continue
		}
		cur.text += "\n" + t
		switch {
		case strings.HasPrefix(strings.ToLower(t), "technologies:"):
			cur.tech = append(cur.tech, splitCvList(t[len("technologies:"):])...)
		case strings.HasPrefix(t, "- ") || strings.HasPrefix(t, "* "):
			cur.bullets = append(cur.bullets, strings.TrimSpace(t[2:]))
		}
	}
	return jobs
}

// splitCvList ділить "a, b (c, d), e" на назви без уточнень у дужках.
func splitCvList(s string) []string {
	var out []string
	for _, p := range strings.Split(reCvParens.ReplaceAllString(s, ""), ",") {
		if p = strings.TrimSpace(strings.Trim(p, " .")); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// cvNorm зводить назву до слів: "Next.js" → "nextjs", "Express.js" → "express".
func cvNorm(s string) string {
	s = strings.ToLower(s)
	s = strings.ReplaceAll(s, ".", "")
	s = strings.ReplaceAll(s, "-", " ")
	words := reCvWord.FindAllString(s, -1)
	for i, w := range words {
		if w == "expressjs" {
			words[i] = "express"
		}
	}
	return " " + strings.Join(words, " ") + " "
}

// cvHas: усі слова назви є в тексті роботи (порядок не важливий, "REST API" ⊂ "Admin API (GraphQL, REST)").
func cvHas(jobText, term string) bool {
	text := cvNorm(jobText)
	for _, w := range strings.Fields(cvNorm(term)) {
		if !strings.Contains(text, " "+w+" ") {
			return false
		}
	}
	return true
}

// cvMentions: назва стоїть у тексті цілою фразою.
func cvMentions(text, term string) bool {
	t := strings.TrimSpace(cvNorm(term))
	return t != "" && strings.Contains(cvNorm(text), " "+t+" ")
}

func checkTailoredCV(original, tailored string) []string {
	origJobs := map[string]cvJob{}
	vocab := map[string]string{} // норма → як написано
	for _, j := range parseCvJobs(original) {
		origJobs[strings.ToLower(j.company)] = j
		for _, t := range j.tech {
			vocab[cvNorm(t)] = t
		}
	}
	for _, line := range strings.Split(cvSection(original, "Skills"), "\n") {
		if i := strings.Index(line, ":**"); i >= 0 {
			line = line[i+3:]
		} else if i := strings.Index(line, ":"); i >= 0 {
			line = line[i+1:]
		}
		for _, t := range splitCvList(line) {
			vocab[cvNorm(t)] = t
		}
	}

	var out []string
	for _, j := range parseCvJobs(tailored) {
		o, ok := origJobs[strings.ToLower(j.company)]
		if !ok {
			out = append(out, fmt.Sprintf("%s: такої роботи немає в оригінальному CV.", j.company))
			continue
		}
		var foreign []string
		for _, t := range j.tech {
			if !cvHas(o.text, t) {
				foreign = append(foreign, t)
			}
		}
		if len(foreign) > 0 {
			out = append(out, fmt.Sprintf("%s: у «Technologies» є %s, а в цій роботі в оригіналі їх немає.", j.company, strings.Join(foreign, ", ")))
		}
		for _, b := range j.bullets {
			var extra []string
			for _, t := range vocab {
				if len(strings.TrimSpace(cvNorm(t))) < 2 || !cvMentions(b, t) || cvHas(o.text, t) {
					continue
				}
				extra = append(extra, t)
			}
			if len(extra) > 0 {
				out = append(out, fmt.Sprintf("%s: пункт згадує %s, а в цій роботі в оригіналі цього немає: «%s»", j.company, strings.Join(sortedUnique(extra), ", "), b))
			}
		}
		if strings.Contains(strings.ToLower(j.heading), "shopify") {
			has := false
			for _, b := range j.bullets {
				if strings.Contains(strings.ToLower(b), "shopify") {
					has = true
					break
				}
			}
			if !has {
				out = append(out, fmt.Sprintf("%s: у назві посади є Shopify, а в пунктах його немає.", j.company))
			}
		}
	}
	return out
}

func sortedUnique(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for i := 1; i < len(out); i++ {
		for k := i; k > 0 && out[k] < out[k-1]; k-- {
			out[k], out[k-1] = out[k-1], out[k]
		}
	}
	return out
}

// addCvChecks заповнює Checks для адаптованих CV вакансії.
func (a *App) addCvChecks(docs []Document) {
	var original string
	for i := range docs {
		d := &docs[i]
		if d.Kind != "cv" || d.Original || d.VacancyID == nil || d.Content == "" {
			continue
		}
		if original == "" {
			if err := a.db.QueryRow(`SELECT content FROM documents WHERE kind = 'cv' AND original = 1 ORDER BY id DESC LIMIT 1`).Scan(&original); err != nil || original == "" {
				return
			}
		}
		d.Checks = checkTailoredCV(original, d.Content)
	}
}
