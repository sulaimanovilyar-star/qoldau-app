package main

// Проверка перед каждым выпуском (tools/publish запускает все тесты): в исходниках нет ключей,
// паролей от внешних сервисов и файлов с данными. Репозиторий открытый: всё, что в нём есть, видит любой.

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestNoSecretsInSource(t *testing.T) {
	// имена файлов, которых в исходниках быть не должно
	badName := regexp.MustCompile(`(?i)(^|/)(signing\.key|secret\.key|\.env|id_rsa|id_ed25519|credentials\.json|qoldau\.db(-wal|-shm)?|[^/]*\.pem|[^/]*\.pfx|[^/]*\.p12)$`)
	// содержимое: закрытые ключи и ключи доступа к сервисам
	badText := []*regexp.Regexp{
		regexp.MustCompile(`-----BEGIN [A-Z ]*` + `PRIVATE KEY-----`),
		regexp.MustCompile(`\bsk-(proj-)?[A-Za-z0-9_-]{32,}`),                                    // OpenAI
		regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{32,}`),                                        // Anthropic
		regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{36,}`),                                       // GitHub
		regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),                                               // AWS
		regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{15,}\.eyJ[A-Za-z0-9_-]{30,}\.[A-Za-z0-9_-]{20,}`), // JWT (например ключ service_role)
		regexp.MustCompile(`(?i)\bservice_role\b["'\s:=]+eyJ`),
	}
	skipDir := map[string]bool{".git": true, "dist": true, "node_modules": true}
	n := 0
	filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		p = filepath.ToSlash(p)
		if d.IsDir() {
			if skipDir[d.Name()] || strings.HasPrefix(d.Name(), ".claude") {
				return filepath.SkipDir
			}
			return nil
		}
		if badName.MatchString(p) {
			t.Errorf("в исходниках файл, которому там не место: %s", p)
		}
		info, _ := d.Info()
		if info == nil || info.Size() > 3<<20 {
			return nil
		}
		switch strings.ToLower(filepath.Ext(p)) {
		case ".go", ".js", ".html", ".css", ".json", ".md", ".txt", ".ps1", ".bat", ".yml", ".yaml", ".toml", ".mod", ".sum", ".sql", "":
		default:
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		n++
		for _, re := range badText {
			if loc := re.FindIndex(b); loc != nil {
				t.Errorf("%s: похоже на секретный ключ (%q…)", p, string(b[loc[0]:min(loc[0]+12, loc[1])]))
			}
		}
		return nil
	})
	if n < 50 {
		t.Fatalf("проверено всего %d файлов — проверка не нашла исходники", n)
	}
}
