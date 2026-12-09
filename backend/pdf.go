package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// PDF з HTML через Chrome у режимі headless: верстка така сама, як у браузері,
// посилання в PDF клікабельні. Шлях до браузера — CHROME_PATH або стандартні місця.

func findChrome() string {
	if p := os.Getenv("CHROME_PATH"); p != "" {
		return p
	}
	for _, p := range []string{
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		"/Applications/Chromium.app/Contents/MacOS/Chromium",
		"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
		"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
	} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "chrome"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}

var errNoChrome = errors.New("не знайдено Chrome для створення PDF (вкажи шлях у CHROME_PATH у файлі .env)")

func htmlToPDF(ctx context.Context, html string) ([]byte, error) {
	chrome := findChrome()
	if chrome == "" {
		return nil, errNoChrome
	}
	dir, err := os.MkdirTemp("", "vm-pdf-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	in, out := filepath.Join(dir, "cv.html"), filepath.Join(dir, "cv.pdf")
	if err := os.WriteFile(in, []byte(html), 0o600); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, chrome,
		"--headless=new", "--disable-gpu", "--no-first-run", "--no-default-browser-check",
		"--user-data-dir="+filepath.Join(dir, "profile"), // окремий профіль — не чіпаємо твій Chrome
		"--no-pdf-header-footer",
		"--print-to-pdf="+out,
		(&url.URL{Scheme: "file", Path: in}).String(),
	)
	msg, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("Chrome не створив PDF: %v %s", err, tail(string(msg), 300))
	}
	pdf, err := os.ReadFile(out)
	if err != nil {
		return nil, fmt.Errorf("Chrome не створив PDF: %s", tail(string(msg), 300))
	}
	return pdf, nil
}

func tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return s[len(s)-n:]
	}
	return s
}

var unsafeFileChars = regexp.MustCompile(`[^\p{L}\p{N}._ -]+`)

// POST /api/pdf {html, filename} — повертає PDF для завантаження.
func (a *App) handlePDF(w http.ResponseWriter, r *http.Request) {
	var in struct {
		HTML     string `json:"html"`
		Filename string `json:"filename"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 5<<20)).Decode(&in); err != nil || strings.TrimSpace(in.HTML) == "" {
		badRequest(w, "потрібен html")
		return
	}
	pdf, err := htmlToPDF(r.Context(), in.HTML)
	if err != nil {
		code := http.StatusBadGateway
		if errors.Is(err, errNoChrome) {
			code = http.StatusNotImplemented
		}
		writeJSONStatus(w, code, map[string]string{"error": err.Error()})
		return
	}
	name := strings.TrimSpace(unsafeFileChars.ReplaceAllString(in.Filename, "_"))
	if name == "" {
		name = "CV"
	}
	if !strings.HasSuffix(strings.ToLower(name), ".pdf") {
		name += ".pdf"
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="cv.pdf"; filename*=UTF-8''%s`, url.PathEscape(name)))
	w.Write(pdf)
}
