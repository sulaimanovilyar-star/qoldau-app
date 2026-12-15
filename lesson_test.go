package main

import (
	"strings"
	"testing"
)

// Урок «Как пользоваться CRM» встроен в программу: страница, картинки и голос отдаются сервером.
func TestCRMLessonFiles(t *testing.T) {
	srv := setupServer(t)
	c := newClient(t, srv)
	st, body, _ := c.get("/crm/", nil)
	if st != 200 || !strings.Contains(string(body), `data-lesson`) || !strings.Contains(string(body), `<script src="lesson.js"></script>`) || !strings.Contains(string(body), `id="lsnHint"`) {
		t.Fatalf("в CRM нет кнопки «Урок» или подсказок: %d", st)
	}
	st, js, _ := c.get("/crm/lesson.js", nil)
	if st != 200 {
		t.Fatalf("lesson.js: %d", st)
	}
	// каждый шаг урока ссылается на свою картинку и свой голос — и они есть
	for _, n := range []string{"s01", "s02", "s03a", "s03b", "s04", "s05a", "s05b", "s06", "s07", "s08", "s09", "s10", "s11"} {
		if !strings.Contains(string(js), "img: '"+n+"'") {
			t.Errorf("шаг с картинкой %s не найден в уроке", n)
		}
		st, b, h := c.get("/crm/lesson/"+n+".jpg", nil)
		if st != 200 || len(b) < 10000 || !strings.HasPrefix(h.Get("Content-Type"), "image/jpeg") {
			t.Errorf("картинка %s: %d, %d байт, %s", n, st, len(b), h.Get("Content-Type"))
		}
	}
	for i := 0; i <= 13; i++ {
		n := "a" + string(rune('0'+i/10)) + string(rune('0'+i%10))
		if !strings.Contains(string(js), "snd: '"+n+"'") {
			t.Errorf("голос %s не подключён к шагу", n)
		}
		st, b, _ := c.get("/crm/lesson/"+n+".webm", nil)
		if st != 200 || len(b) < 5000 || string(b[:4]) != "\x1a\x45\xdf\xa3" {
			t.Errorf("голос %s: %d, %d байт", n, st, len(b))
		}
	}
}
