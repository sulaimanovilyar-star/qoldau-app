// Выпуск версии прямо из Windows, без bash и Python.
// Собирает qoldau.exe, подписывает его, собирает установочный архив и (с -publish) кладёт версию
// в ветку «updates» репозитория. Оттуда программа на сервере берёт её по кнопке «Обновить».
//
//	go run ./tools/publish -version 1.2.2 -notes "Что нового" -publish
//
// Без -publish только собирает и проверяет, ничего не отправляет.
// Секретный ключ подписи: файл %USERPROFILE%\.qoldau\signing.key (или -key <файл>,
// или переменная QOLDAU_SIGNING_KEY). Ключ никогда не кладём в репозиторий.
package main

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

func main() {
	ver := flag.String("version", "", "номер версии, например 1.2.2 (для пробной сборки можно 1.2.2-test)")
	notes := flag.String("notes", "", "что нового: директор видит это перед обновлением")
	keyFile := flag.String("key", defaultKeyPath(), "файл с секретным ключом подписи")
	out := flag.String("out", "dist", "папка для результата")
	publish := flag.Bool("publish", false, "отправить версию в ветку updates на GitHub")
	flag.Parse()
	if err := run(*ver, *notes, *keyFile, *out, *publish); err != nil {
		fmt.Fprintln(os.Stderr, "ОШИБКА:", err)
		os.Exit(1)
	}
}

func defaultKeyPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".qoldau", "signing.key")
}

var verRe = regexp.MustCompile(`^\d+\.\d+\.\d+(-[0-9A-Za-z.]+)?$`)

func run(ver, notes, keyFile, out string, publish bool) error {
	if _, err := os.Stat("go.mod"); err != nil {
		return errors.New("запускайте из корня проекта (где go.mod)")
	}
	if !verRe.MatchString(ver) {
		return errors.New("укажите -version, например 1.2.2")
	}
	pub, err := embeddedPublicKey()
	if err != nil {
		return err
	}
	priv, keyErr := loadKey(keyFile)
	if keyErr == nil && !bytes.Equal(priv.Public().(ed25519.PublicKey), pub) {
		return errors.New("ключ подписи не подходит к публичному ключу в updater.go: программы на серверах отвергнут такую версию")
	}

	var commit, published, publishedSHA string
	if publish {
		if strings.Contains(ver, "-") {
			return errors.New("пробную версию (с «-» в номере) не публикуем")
		}
		if strings.TrimSpace(notes) == "" {
			return errors.New("для публикации нужно -notes: что нового в этой версии")
		}
		if keyErr != nil {
			return fmt.Errorf("без ключа подписи публиковать нельзя: %v", keyErr)
		}
		if commit, published, publishedSHA, err = checkRepo(ver); err != nil {
			return err
		}
	}

	fmt.Println("== Проверка кода")
	if err := sh(nil, "go", "vet", "./..."); err != nil {
		return err
	}
	if err := sh(nil, "go", "test", "./..."); err != nil {
		return err
	}

	rel := filepath.Join(out, "release-"+ver)
	pkg := filepath.Join(rel, "Qoldau")
	if err := os.RemoveAll(rel); err != nil {
		return err
	}
	if err := os.MkdirAll(pkg, 0o755); err != nil {
		return err
	}
	exe := filepath.Join(pkg, "qoldau.exe")
	fmt.Println("== Сборка", ver)
	env := append(os.Environ(), "GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0")
	// -H windowsgui: оконная программа, двойной щелчок не открывает чёрное окно (install_windows.go, app_windows.go)
	if err := sh(env, "go", "build", "-trimpath", "-ldflags", "-s -w -H windowsgui -X main.Version="+ver, "-o", exe, "."); err != nil {
		return err
	}
	files, _ := filepath.Glob(filepath.Join("windows", "*.bat"))
	files = append(files, filepath.Join("windows", "INSTRUKCIYA.html"))
	for _, f := range files {
		if err := copyFile(f, filepath.Join(pkg, filepath.Base(f))); err != nil {
			return err
		}
	}

	sigPath := filepath.Join(rel, "qoldau.exe.sig")
	if keyErr == nil {
		data, err := os.ReadFile(exe)
		if err != nil {
			return err
		}
		sig := ed25519.Sign(priv, data)
		if !ed25519.Verify(pub, data, sig) {
			return errors.New("подпись не проверилась")
		}
		if err := os.WriteFile(sigPath, []byte(base64.StdEncoding.EncodeToString(sig)), 0o644); err != nil {
			return err
		}
		fmt.Println("Подписано ключом, который подходит к updater.go")
	} else {
		fmt.Println("Внимание: сборка без подписи (", keyErr, "). Ставить её можно только вручную, через Obnovit.bat.")
	}

	zipPath := filepath.Join(out, "Qoldau-"+ver+"-windows.zip")
	if err := zipDir(pkg, "Qoldau", zipPath); err != nil {
		return err
	}
	fmt.Println("Установочный архив:", zipPath)
	// один файл: двойной щелчок сам ставит или обновляет программу (install_windows.go)
	single := filepath.Join(out, "Qoldau-"+ver+".exe")
	if err := copyFile(exe, single); err != nil {
		return err
	}
	fmt.Println("Установка одним файлом:", single)

	if !publish {
		fmt.Println("Готово. Ничего не отправлено (нет -publish).")
		return nil
	}

	fmt.Println("== Публикация в ветку updates (сейчас там " + orNone(published) + ")")
	if err := publishUpdates(rel, exe, sigPath, ver, notes, commit, publishedSHA); err != nil {
		return err
	}
	fmt.Printf("Опубликована версия %s (код из коммита %s). Серверы увидят её в «Настройки → Обновление программы».\n", ver, commit[:7])
	return nil
}

func orNone(s string) string {
	if s == "" {
		return "ничего"
	}
	return s
}

// embeddedPublicKey берёт публичный ключ из updater.go: именно им программа проверяет обновления.
func embeddedPublicKey() (ed25519.PublicKey, error) {
	src, err := os.ReadFile("updater.go")
	if err != nil {
		return nil, err
	}
	m := regexp.MustCompile(`updatePublicKey\s*=\s*"([^"]+)"`).FindSubmatch(src)
	if m == nil {
		return nil, errors.New("в updater.go не найден updatePublicKey")
	}
	pub, err := base64.StdEncoding.DecodeString(string(m[1]))
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return nil, errors.New("updatePublicKey в updater.go испорчен")
	}
	return pub, nil
}

func loadKey(file string) (ed25519.PrivateKey, error) {
	s := strings.TrimSpace(os.Getenv("QOLDAU_SIGNING_KEY"))
	if s == "" {
		b, err := os.ReadFile(file)
		if err != nil {
			return nil, fmt.Errorf("нет файла ключа %s", file)
		}
		s = strings.TrimSpace(string(b))
	}
	seed, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New("ключ подписи испорчен (ожидается base64 от 32 байт, как делает tools/keygen)")
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

// checkRepo: публикуем только код, который уже лежит в GitHub, и только версию новее опубликованной.
func checkRepo(ver string) (commit, published, publishedSHA string, err error) {
	if err = sh(nil, "git", "fetch", "-q", "origin"); err != nil {
		return
	}
	st, err := gitOut("status", "--porcelain")
	if err != nil {
		return
	}
	if st != "" {
		err = errors.New("есть несохранённые изменения: сначала коммит и отправка в GitHub")
		return
	}
	head, _ := gitOut("rev-parse", "HEAD")
	remote, err := gitOut("rev-parse", "origin/main")
	if err != nil {
		return
	}
	if head != remote {
		err = errors.New("код здесь и в GitHub (origin/main) отличается: сначала отправьте или заберите изменения")
		return
	}
	commit = head
	if sha, e := gitOut("rev-parse", "-q", "--verify", "origin/updates"); e == nil {
		publishedSHA = sha
		raw, e := gitOut("show", "origin/updates:latest.json")
		if e != nil {
			err = fmt.Errorf("не прочитать latest.json в ветке updates: %v", e)
			return
		}
		var info struct {
			Version string `json:"version"`
		}
		if e := json.Unmarshal([]byte(raw), &info); e != nil {
			err = fmt.Errorf("испорчен latest.json в ветке updates: %v", e)
			return
		}
		published = info.Version
		if !newer(ver, published) {
			err = fmt.Errorf("версия %s не новее опубликованной %s", ver, published)
			return
		}
	}
	return
}

// publishUpdates заменяет содержимое ветки updates новой версией.
// В ветке хранится только последняя версия, чтобы репозиторий не разрастался.
// --force-with-lease: если кто-то успел опубликовать после нашей проверки, ничего не затрём.
func publishUpdates(rel, exe, sig, ver, notes, commit, expectSHA string) error {
	remote, err := gitOut("remote", "get-url", "origin")
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "qoldau-publish-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	for _, f := range [][2]string{{exe, "qoldau.exe"}, {sig, "qoldau.exe.sig"}} {
		if err := copyFile(f[0], filepath.Join(tmp, f[1])); err != nil {
			return err
		}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.Encode(map[string]string{"version": ver, "notes": strings.TrimSpace(notes), "commit": commit})
	if err := os.WriteFile(filepath.Join(tmp, "latest.json"), buf.Bytes(), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(rel, "latest.json"), buf.Bytes(), 0o644); err != nil {
		return err
	}
	git := func(args ...string) error { return sh(nil, "git", append([]string{"-C", tmp}, args...)...) }
	if err := git("init", "-q", "-b", "updates"); err != nil {
		return err
	}
	if err := git("add", "-A"); err != nil {
		return err
	}
	if err := git("-c", "user.name=Qoldau release", "-c", "user.email=release@qoldau.local", "commit", "-q", "-m", "Версия "+ver); err != nil {
		return err
	}
	if err := git("push", "-q", "--force-with-lease=updates:"+expectSHA, remote, "HEAD:updates"); err != nil {
		return errors.New("GitHub не принял версию (возможно, кто-то опубликовал свою только что): проверьте ветку updates и повторите")
	}
	want, _ := gitOut("-C", tmp, "rev-parse", "HEAD")
	got, err := gitOut("ls-remote", remote, "refs/heads/updates")
	if err != nil || !strings.HasPrefix(got, want) {
		return errors.New("после отправки ветка updates на GitHub не та, что ожидалась: проверьте вручную")
	}
	return nil
}

func newer(a, b string) bool {
	pa, pb := parts(a), parts(b)
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			return pa[i] > pb[i]
		}
	}
	return strings.Contains(b, "-") && !strings.Contains(a, "-")
}

func parts(v string) [3]int {
	v = strings.SplitN(strings.TrimPrefix(strings.TrimSpace(v), "v"), "-", 2)[0]
	var out [3]int
	for i, p := range strings.SplitN(v, ".", 3) {
		out[i], _ = strconv.Atoi(p)
	}
	return out
}

func sh(env []string, name string, args ...string) error {
	c := exec.Command(name, args...)
	c.Stdout, c.Stderr, c.Env = os.Stdout, os.Stderr, env
	if err := c.Run(); err != nil {
		return fmt.Errorf("%s %s: %v", name, strings.Join(args, " "), err)
	}
	return nil
}

func gitOut(args ...string) (string, error) {
	var o, e bytes.Buffer
	c := exec.Command("git", args...)
	c.Stdout, c.Stderr = &o, &e
	if err := c.Run(); err != nil {
		return "", fmt.Errorf("git %s: %v %s", strings.Join(args, " "), err, strings.TrimSpace(e.String()))
	}
	return strings.TrimSpace(o.String()), nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	o, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(o, in); err != nil {
		o.Close()
		return err
	}
	return o.Close()
}

// zipDir упаковывает папку в архив с путями через «/», чтобы архив открывался в любой программе.
func zipDir(dir, prefix, dst string) error {
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(f)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		h, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		h.Name = prefix + "/" + e.Name()
		h.Method = zip.Deflate
		w, err := zw.CreateHeader(h)
		if err != nil {
			return err
		}
		in, err := os.Open(filepath.Join(dir, e.Name()))
		if err != nil {
			return err
		}
		_, err = io.Copy(w, in)
		in.Close()
		if err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return f.Close()
}
