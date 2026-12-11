package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
	"time"
)

// teamIDs: должность → id учётки (и "director").
func teamIDs(t *testing.T, dir *client) map[string]int64 {
	t.Helper()
	m := dir.ok("GET", "/api/meta", nil)
	out := map[string]int64{}
	for _, x := range m["users"].([]any) {
		u := x.(map[string]any)
		out[u["role"].(string)] = num(u["id"])
	}
	return out
}

func rowsOf(m map[string]any) []map[string]any {
	out := []map[string]any{}
	l, _ := m["rows"].([]any)
	for _, x := range l {
		out = append(out, x.(map[string]any))
	}
	return out
}

func hasRow(rows []map[string]any, key string, val any) bool {
	for _, r := range rows {
		if fmt.Sprint(r[key]) == fmt.Sprint(val) {
			return true
		}
	}
	return false
}

func TestTasksRights(t *testing.T) {
	dir, emp := setupTeam(t)
	id := teamIDs(t, dir)
	docs, apply, visa := emp["docs"], emp["apply"], emp["visa"]

	// сотрудник ставит задачу коллеге
	tid := num(docs.ok("POST", "/api/tasks", map[string]any{"title": "Проверь пакет", "body": "до обеда", "assignee_id": id["apply"], "due": "2030-01-10", "importance": "high"})["id"])
	path := fmt.Sprintf("/api/tasks/%d", tid)

	// исполнитель видит в «Мне поручили», постановщик — в «Я поручил», чужой — нигде
	if !hasRow(rowsOf(apply.ok("GET", "/api/tasks?box=mine", nil)), "id", tid) {
		t.Fatal("исполнитель не видит задачу")
	}
	if !hasRow(rowsOf(docs.ok("GET", "/api/tasks?box=given", nil)), "id", tid) {
		t.Fatal("постановщик не видит задачу")
	}
	for _, box := range []string{"mine", "given"} {
		if hasRow(rowsOf(visa.ok("GET", "/api/tasks?box="+box, nil)), "id", tid) {
			t.Fatal("чужой сотрудник видит задачу")
		}
	}
	visa.no("GET", path, nil)
	visa.no("GET", "/api/tasks?box=all", nil)
	visa.no("POST", path+"/status", map[string]any{"status": "done"})
	visa.no("PATCH", path, map[string]any{"title": "взлом"})
	visa.no("POST", path+"/cancel", nil)
	if !hasRow(rowsOf(dir.ok("GET", "/api/tasks?box=all", nil)), "id", tid) {
		t.Fatal("директор не видит задачу")
	}
	if d := dir.ok("GET", path, nil); d["due"] != "2030-01-10 19:00" {
		t.Errorf("срок без времени — конец рабочего дня: %v", d["due"])
	}

	// значок: новая срочная задача; «увидел» не гасит срочную без подтверждения
	c := apply.ok("GET", "/api/inbox", nil)["tasks"].(map[string]any)
	if num(c["mine_new"]) != 1 || num(c["badge"]) != 1 {
		t.Fatalf("значок у исполнителя: %v", c)
	}
	apply.ok("POST", "/api/tasks/seen", nil)
	if c := apply.ok("GET", "/api/inbox", nil)["tasks"].(map[string]any); num(c["mine_new"]) != 1 {
		t.Fatalf("срочная задача должна ждать подтверждения: %v", c)
	}
	apply.ok("POST", path+"/ack", nil)

	// статус меняет только исполнитель и только по порядку; постановщик не может «выполнить» за него
	docs.no("POST", path+"/status", map[string]any{"status": "done"})
	apply.ok("POST", path+"/status", map[string]any{"status": "in_progress"})
	apply.no("POST", path+"/status", map[string]any{"status": "accepted"})
	apply.no("POST", path+"/cancel", nil) // отменяет постановщик или директор
	apply.no("PATCH", path, map[string]any{"due": "2030-02-01"})
	apply.ok("POST", path+"/status", map[string]any{"status": "done", "result": "Проверила, всё на месте"})
	apply.no("POST", path+"/status", map[string]any{"status": "in_progress"})
	d := docs.ok("GET", path, nil)
	if d["status"] != "done" || d["result"] != "Проверила, всё на месте" || len(d["log"].([]any)) < 4 {
		t.Fatalf("после выполнения: %v", d)
	}
	docs.ok("POST", path+"/reopen", map[string]any{"reason": "Нет перевода аттестата"})
	if d := apply.ok("GET", path, nil); d["status"] != "todo" || d["seen_at"] != "" {
		t.Fatalf("вернули в работу: %v", d)
	}
	docs.ok("PATCH", path, map[string]any{"assignee_id": id["visa"]}) // передал другому
	if !hasRow(rowsOf(visa.ok("GET", "/api/tasks?box=mine", nil)), "id", tid) || hasRow(rowsOf(apply.ok("GET", "/api/tasks?box=mine", nil)), "id", tid) {
		t.Fatal("после передачи задача должна уйти к новому исполнителю")
	}
	dir.ok("POST", path+"/cancel", map[string]any{"reason": "не нужно"})
	docs.no("PATCH", path, map[string]any{"title": "x"}) // закрытую не меняют

	// задача себе — напоминание, не «новая»
	docs.ok("POST", "/api/tasks", map[string]any{"title": "Позвонить родителям", "assignee_id": id["docs"]})
	if c := docs.ok("GET", "/api/inbox", nil)["tasks"].(map[string]any); num(c["mine_new"]) != 0 {
		t.Fatalf("задача себе не должна быть новой: %v", c)
	}
	docs.no("POST", "/api/tasks", map[string]any{"title": "", "assignee_id": id["apply"]})
	docs.no("POST", "/api/tasks", map[string]any{"title": "x"})                      // без исполнителя
	docs.no("POST", "/api/tasks", map[string]any{"title": "x", "assignee_id": 9999}) // нет такого
	docs.no("POST", "/api/tasks", map[string]any{"title": "x", "assignee_id": id["apply"], "due": "завтра"})

	// просроченная задача видна директору как просрочка
	old := now().Add(-48 * time.Hour).Format("2006-01-02 15:04")
	oid := num(docs.ok("POST", "/api/tasks", map[string]any{"title": "Сдать визу", "assignee_id": id["visa"], "due": old})["id"])
	od := dir.ok("GET", "/api/tasks?box=overdue", nil)
	if !hasRow(rowsOf(od), "id", oid) || num(od["counts"].(map[string]any)["all_overdue"]) != 1 {
		t.Fatalf("директор не видит просроченную задачу: %v", od)
	}
	if c := dir.ok("GET", "/api/inbox", nil)["tasks"].(map[string]any); num(c["badge"]) < 1 {
		t.Fatalf("значок у директора: %v", c)
	}
	if c := visa.ok("GET", "/api/inbox", nil)["tasks"].(map[string]any); num(c["mine_overdue"]) != 1 {
		t.Fatalf("просрочка у исполнителя: %v", c)
	}

	// задача по студенту: только по своему студенту, пишется в историю
	sid := num(docs.ok("POST", "/api/students", map[string]any{"name": "Айдана Сериккызы"})["id"])
	visa.no("POST", "/api/tasks", map[string]any{"title": "x", "assignee_id": id["visa"], "student_id": sid}) // чужой студент
	st := num(docs.ok("POST", "/api/tasks", map[string]any{"title": "Сделать перевод аттестата", "assignee_id": id["docs"], "student_id": sid})["id"])
	docs.ok("POST", fmt.Sprintf("/api/tasks/%d/status", st), map[string]any{"status": "done", "result": "готово"})
	if l := rowsOf(docs.ok("GET", fmt.Sprintf("/api/tasks?student=%d", sid), nil)); len(l) != 1 || l[0]["student"] != "Айдана Сериккызы" {
		t.Fatalf("задачи студента: %v", l)
	}
	visa.no("GET", fmt.Sprintf("/api/tasks?student=%d", sid), nil)
	h := fmt.Sprint(dir.ok("GET", fmt.Sprintf("/api/students/%d", sid), nil)["history"])
	if !strings.Contains(h, "Поставил задачу «Сделать перевод аттестата»") || !strings.Contains(h, "Выполнена задача «Сделать перевод аттестата»: готово") {
		t.Fatalf("история студента: %s", h)
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM audit WHERE action='Поставил задачу'`).Scan(&n)
	if n < 3 {
		t.Errorf("постановка задач не попала в журнал: %d", n)
	}
	// в журнале видно, какую задачу поставили и по какому студенту
	n = 0
	db.QueryRow(`SELECT COUNT(*) FROM audit WHERE action='Поставил задачу' AND student_id=? AND detail LIKE '%Сделать перевод аттестата%'`, sid).Scan(&n)
	if n != 1 {
		t.Errorf("в журнале нет названия задачи и студента: %d", n)
	}
}

func TestFeedRights(t *testing.T) {
	dir, emp := setupTeam(t)
	id := teamIDs(t, dir)
	docs, apply, visa := emp["docs"], emp["apply"], emp["visa"]

	docs.no("POST", "/api/feed", map[string]any{"body": "Внимание всем", "important": true}) // объявления — директор
	pid := num(docs.ok("POST", "/api/feed", map[string]any{"body": "Кто знает адрес визового центра?", "mentions": []int64{id["visa"]}})["id"])
	if n := num(visa.ok("GET", "/api/inbox", nil)["feed_new"]); n != 1 {
		t.Fatalf("новое в ленте у коллеги: %d", n)
	}
	f := visa.ok("GET", "/api/feed", nil)
	if !hasRow(rowsOf(f), "id", pid) {
		t.Fatal("коллега не видит запись")
	}
	if n := num(visa.ok("GET", "/api/inbox", nil)["feed_new"]); n != 0 {
		t.Fatalf("после открытия ленты значок должен погаснуть: %d", n)
	}
	visa.ok("POST", fmt.Sprintf("/api/feed/%d/comments", pid), map[string]any{"body": "Абая 10"})
	visa.ok("POST", fmt.Sprintf("/api/feed/%d/like", pid), nil)
	if n := num(docs.ok("GET", "/api/inbox", nil)["feed_new"]); n != 1 {
		t.Fatalf("автору — новый комментарий: %d", n)
	}
	visa.no("DELETE", fmt.Sprintf("/api/feed/%d", pid), nil) // чужую запись не удалить
	visa.no("POST", fmt.Sprintf("/api/feed/%d/pin", pid), map[string]any{"pinned": true})

	// важное объявление директора: «Ознакомлен», директор видит, кто ещё нет
	aid := num(dir.ok("POST", "/api/feed", map[string]any{"body": "С понедельника работаем с 9:00", "important": true, "pinned": true})["id"])
	apply.ok("POST", fmt.Sprintf("/api/feed/%d/ack", aid), nil)
	apply.no("POST", fmt.Sprintf("/api/feed/%d/ack", pid), nil) // обычную запись подтверждать не нужно
	df := dir.ok("GET", "/api/feed", nil)
	pinned := df["pinned"].([]any)
	if len(pinned) != 1 {
		t.Fatalf("закреплённое объявление: %v", pinned)
	}
	pp := pinned[0].(map[string]any)
	if len(pp["ack_yes"].([]any)) != 1 || len(pp["ack_no"].([]any)) != 4 {
		t.Fatalf("кто ознакомился: %v / %v", pp["ack_yes"], pp["ack_no"])
	}
	if f := apply.ok("GET", "/api/feed", nil)["pinned"].([]any)[0].(map[string]any); f["acked"] != true || f["ack_no"] != nil {
		t.Fatalf("сотрудник не должен видеть, кто не ознакомился: %v", f)
	}

	// событие цепочки: видят прежний и новый ответственный и директор, остальные — нет
	sid := num(docs.ok("POST", "/api/students", map[string]any{"name": "Ерасыл Нурланулы"})["id"])
	dir.ok("POST", fmt.Sprintf("/api/students/%d/move", sid), map[string]any{"stage": 1, "sub": 0, "owner_id": id["apply"]})
	ev := func(c *client) bool {
		for _, r := range rowsOf(c.ok("GET", "/api/feed?kind=event", nil)) {
			if r["student"] == "Ерасыл Нурланулы" {
				return true
			}
		}
		return false
	}
	if !ev(dir) || !ev(docs) || !ev(apply) {
		t.Fatal("событие о передаче студента должны видеть директор, прежний и новый ответственный")
	}
	if ev(visa) {
		t.Fatal("чужой сотрудник видит событие о студенте")
	}
	// событием нельзя поделиться — иначе имя студента увидят все
	var evID int64
	db.QueryRow(`SELECT id FROM feed_posts WHERE kind='event' ORDER BY id DESC LIMIT 1`).Scan(&evID)
	apply.no("POST", "/api/feed", map[string]any{"repost_of": evID, "body": "смотрите"})
	visa.no("DELETE", fmt.Sprintf("/api/feed/%d", evID), nil)
	apply.no("DELETE", fmt.Sprintf("/api/feed/%d", evID), nil) // событие удаляет только директор

	dir.ok("DELETE", fmt.Sprintf("/api/feed/%d", pid), nil)
	if hasRow(rowsOf(visa.ok("GET", "/api/feed", nil)), "id", pid) {
		t.Fatal("удалённая запись осталась")
	}
}

func (c *client) attach(name string, data []byte) (int, map[string]any) {
	c.t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fw, _ := w.CreateFormFile("file", name)
	fw.Write(data)
	w.Close()
	req, _ := http.NewRequest("POST", c.srv.URL+"/api/attachments", &buf)
	req.Header.Set("X-Qoldau", "1")
	req.Header.Set("Content-Type", w.FormDataContentType())
	res, err := c.h.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	var m map[string]any
	jsonDecode(res, &m)
	return res.StatusCode, m
}

func TestMessagesRights(t *testing.T) {
	dir, emp := setupTeam(t)
	id := teamIDs(t, dir)
	docs, apply, visa := emp["docs"], emp["apply"], emp["visa"]

	docs.ok("POST", fmt.Sprintf("/api/chats/dm/%d", id["apply"]), map[string]any{"body": "Привет, документы Айданы у тебя"})
	docs.no("POST", fmt.Sprintf("/api/chats/dm/%d", id["docs"]), map[string]any{"body": "себе"})
	docs.no("POST", "/api/chats/dm/9999", map[string]any{"body": "никому"})
	if n := num(apply.ok("GET", "/api/inbox", nil)["dm_unread"]); n != 1 {
		t.Fatalf("непрочитанное у получателя: %d", n)
	}
	l := rowsOf(apply.ok("GET", fmt.Sprintf("/api/chats/dm/%d", id["docs"]), nil))
	if len(l) != 1 || l[0]["body"] != "Привет, документы Айданы у тебя" {
		t.Fatalf("переписка у получателя: %v", l)
	}
	if n := num(apply.ok("GET", "/api/inbox", nil)["dm_unread"]); n != 0 {
		t.Fatalf("после открытия — прочитано: %d", n)
	}
	if l := rowsOf(docs.ok("GET", fmt.Sprintf("/api/chats/dm/%d", id["apply"]), nil)); l[0]["read_at"] == "" {
		t.Fatal("отправитель должен видеть «прочитано»")
	}
	// чужой сотрудник не видит переписку двоих ни с какой стороны
	for _, p := range []int64{id["docs"], id["apply"]} {
		if l := rowsOf(visa.ok("GET", fmt.Sprintf("/api/chats/dm/%d", p), nil)); len(l) != 0 {
			t.Fatalf("чужой сотрудник видит переписку: %v", l)
		}
	}
	visa.no("GET", fmt.Sprintf("/api/chats/pair?a=%d&b=%d", id["docs"], id["apply"]), nil)
	ch := visa.ok("GET", "/api/chats", nil)
	if ch["pairs"] != nil {
		t.Fatal("сотруднику не положен список чужих переписок")
	}
	// директор видит переписку сотрудников, и это пишется в журнал
	pairs := dir.ok("GET", "/api/chats", nil)["pairs"].([]any)
	if len(pairs) != 1 {
		t.Fatalf("переписки сотрудников у директора: %v", pairs)
	}
	p := pairs[0].(map[string]any)
	if l := rowsOf(dir.ok("GET", fmt.Sprintf("/api/chats/pair?a=%v&b=%v", p["a"], p["b"]), nil)); len(l) != 1 {
		t.Fatalf("директор не видит переписку: %v", l)
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM audit WHERE action='Смотрел переписку сотрудников'`).Scan(&n)
	if n != 1 {
		t.Errorf("просмотр чужой переписки не попал в журнал: %d", n)
	}

	// общий чат: пишут и читают все, удаляет директор, автор — своё
	mid := num(apply.ok("POST", "/api/chats/all", map[string]any{"body": "Всем привет!"})["id"])
	for _, c := range []*client{docs, visa, dir} {
		if num(c.ok("GET", "/api/inbox", nil)["chat_unread"]) != 1 {
			t.Fatal("новое в общем чате не видно")
		}
		if !hasRow(rowsOf(c.ok("GET", "/api/chats/all", nil)), "id", mid) {
			t.Fatal("общий чат не видят все")
		}
	}
	visa.no("DELETE", fmt.Sprintf("/api/messages/%d", mid), nil)
	mine := num(visa.ok("POST", "/api/chats/all", map[string]any{"body": "опечатка"})["id"])
	visa.ok("DELETE", fmt.Sprintf("/api/messages/%d", mine), nil)
	dir.ok("DELETE", fmt.Sprintf("/api/messages/%d", mid), nil)
	for _, r := range rowsOf(docs.ok("GET", "/api/chats/all", nil)) {
		if r["deleted"] != true || r["body"] != "" {
			t.Fatalf("удалённое сообщение должно быть без текста: %v", r)
		}
	}
	// «важное» сообщение — только директор
	docs.ok("POST", fmt.Sprintf("/api/chats/dm/%d", id["apply"]), map[string]any{"body": "срочно", "important": true})
	var imp int
	db.QueryRow(`SELECT important FROM messages WHERE body='срочно'`).Scan(&imp)
	if imp != 0 {
		t.Error("сотрудник не отправляет «важное»")
	}

	// файлы: только PDF/фото/видео, зашифрованы, видит только тот, кто видит сообщение
	if code, _ := docs.attach("virus.exe", []byte("MZ")); code == 200 {
		t.Fatal("exe прикрепился")
	}
	code, a := docs.attach("pasport.pdf", []byte("%PDF-1.4 секрет"))
	if code != 200 {
		t.Fatalf("загрузка файла: %d %v", code, a)
	}
	fid := num(a["id"])
	apply.no("POST", fmt.Sprintf("/api/chats/dm/%d", id["docs"]), map[string]any{"body": "чужой файл", "files": []int64{fid}})
	docs.ok("POST", fmt.Sprintf("/api/chats/dm/%d", id["apply"]), map[string]any{"body": "паспорт", "files": []int64{fid}})
	fp := fmt.Sprintf("/api/attachments/%d", fid)
	if code, b, _ := apply.get(fp, map[string]string{"Sec-Fetch-Dest": "empty"}); code != 200 || string(b) != "%PDF-1.4 секрет" {
		t.Fatalf("получатель не открыл файл: %d", code)
	}
	if code, _, _ := apply.get(fp, map[string]string{"Sec-Fetch-Dest": "document"}); code == 200 {
		t.Fatal("сотрудник открыл PDF отдельной вкладкой (скачивание)")
	}
	if code, _, _ := visa.get(fp, map[string]string{"Sec-Fetch-Dest": "empty"}); code != 404 {
		t.Fatalf("чужой сотрудник открыл файл: %d", code)
	}
	if code, _, _ := dir.get(fp+"?dl=1", nil); code != 200 {
		t.Fatal("директор не скачал файл")
	}
	var path string
	db.QueryRow(`SELECT path FROM attachments WHERE id=?`, fid).Scan(&path)
	if !isEncrypted(filesDir + "/" + path) {
		t.Fatal("файл на диске не зашифрован")
	}
}

func TestCommsImport(t *testing.T) {
	dir, emp := setupTeam(t)
	id := teamIDs(t, dir)
	profiles := "id,email,full_name\nu-dir,director@x.kz,Директор Бугмашины\nu-docs,udocs@x.kz,Сотрудник docs\nu-apply,aaa@x.kz,Сотрудник apply\nu-gone,gone@x.kz,Уволенная Айгуль\n"
	dms := "id,sender_id,recipient_id,body,priority,read_at,acknowledged_at,created_at,task_title,task_status,task_importance,task_due_at,task_started_at,task_completed_at,task_result,task_related_type,task_related_id,task_related_label,attachments\n" +
		"m1,u-docs,u-apply,Привет,normal,2026-07-18 10:00:00+00,,2026-07-18 09:00:00+00,,,,,,,,,,,\n" +
		"m2,u-dir,u-docs,Срочно позвони,critical,,,2026-07-19 09:00:00+00,,,,,,,,,,," + `"[{""name"":""scan.pdf""}]"` + "\n" +
		"t1,u-dir,u-docs,Собрать документы,task,,,2026-07-20 09:00:00+00,Документы Айданы,in_progress,high,2026-07-25T12:00:00+00:00,,,,client,c1,Айдана Сериккызы,\n" +
		"t2,u-dir,u-gone,Старое дело,task,,,2026-07-01 09:00:00+00,Старое,done,normal,,,2026-07-02 09:00:00+00,Сделано,general,,,\n"
	posts := "id,author_id,author_name,body,media,created_at,repost_of,mentions\n" +
		"p1,u-docs,Сотрудник docs,Первая запись,[],2026-08-01 09:00:00+00,,{u-apply}\n" +
		"p2,u-apply,,Репост,[],2026-08-02 09:00:00+00,p1,{}\n"
	comments := "id,post_id,author_id,author_name,body,created_at,parent_id,mentions\nc1,p1,u-apply,Сотрудник apply,Согласна,2026-08-01 10:00:00+00,,{}\nc2,p1,u-docs,,Спасибо,2026-08-01 11:00:00+00,c1,{}\n"
	likes := "post_id,user_id,created_at\np1,u-apply,2026-08-01 10:00:00+00\np1,u-gone,2026-08-01 10:00:00+00\n"
	sid := num(dir.ok("POST", "/api/students", map[string]any{"name": "Айдана Сериккызы"})["id"])

	send := func(commit bool, c *client) (int, map[string]any) {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		if commit {
			w.WriteField("commit", "1")
		}
		for name, data := range map[string]string{"user_profiles.csv": profiles, "direct_messages.csv": dms, "feed_posts.csv": posts, "feed_comments.csv": comments, "feed_likes.csv": likes} {
			fw, _ := w.CreateFormFile("file", name)
			fw.Write([]byte(data))
		}
		w.Close()
		req, _ := http.NewRequest("POST", c.srv.URL+"/api/comms/import", &buf)
		req.Header.Set("X-Qoldau", "1")
		req.Header.Set("Content-Type", w.FormDataContentType())
		res, err := c.h.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var m map[string]any
		jsonDecode(res, &m)
		return res.StatusCode, m
	}
	if code, _ := send(true, emp["docs"]); code != 403 {
		t.Fatalf("сотрудник не переносит: %d", code)
	}
	code, rep := send(false, dir)
	if code != 200 || num(rep["tasks_new"]) != 2 || num(rep["msgs_new"]) != 2 || num(rep["posts_new"]) != 2 || num(rep["comments_new"]) != 2 || rep["done"] == true {
		t.Fatalf("предпросмотр: %d %v", code, rep)
	}
	var n int
	db.QueryRow(`SELECT (SELECT COUNT(*) FROM tasks)+(SELECT COUNT(*) FROM messages)+(SELECT COUNT(*) FROM feed_posts)`).Scan(&n)
	if n != 0 {
		t.Fatal("предпросмотр записал данные")
	}
	if !strings.Contains(fmt.Sprint(rep["unmatched"]), "Уволенная Айгуль") || !strings.Contains(fmt.Sprint(rep["matched"]), "Сотрудник docs") {
		t.Fatalf("сопоставление людей: %v / %v", rep["matched"], rep["unmatched"])
	}
	code, rep = send(true, dir)
	if code != 200 || rep["done"] != true {
		t.Fatalf("перенос: %d %v", code, rep)
	}
	// в журнале предпросмотр отличается от переноса
	var pre, done int
	db.QueryRow(`SELECT COALESCE(SUM(detail LIKE 'предпросмотр%'),0),COALESCE(SUM(detail=''),0) FROM audit WHERE action='Перенёс задачи, ленту и сообщения из Бугмашины'`).Scan(&pre, &done)
	if pre != 1 || done != 1 {
		t.Errorf("журнал переноса: предпросмотров %d, переносов %d", pre, done)
	}
	// повтор не создаёт дублей
	code, rep = send(true, dir)
	if code != 200 || num(rep["tasks_new"])+num(rep["msgs_new"])+num(rep["posts_new"])+num(rep["comments_new"]) != 0 {
		t.Fatalf("повторный перенос: %v", rep)
	}
	db.QueryRow(`SELECT COUNT(*) FROM tasks`).Scan(&n)
	if n != 2 {
		t.Fatalf("задач после двух переносов: %d", n)
	}
	// задача пришла к сотруднику, привязана к студенту, срок в местном времени
	l := rowsOf(emp["docs"].ok("GET", "/api/tasks?box=mine", nil))
	if len(l) != 1 || l[0]["title"] != "Документы Айданы" || num(l[0]["student_id"]) != sid || l[0]["status"] != "in_progress" || l[0]["importance"] != "high" {
		t.Fatalf("перенесённая задача: %v", l)
	}
	if want := time.Date(2026, 7, 25, 12, 0, 0, 0, time.UTC).In(time.Local).Format("2006-01-02 15:04"); l[0]["due"] != want {
		t.Errorf("срок: %v, ждали %v", l[0]["due"], want)
	}
	// задачу уволенной видит только директор
	if !hasRow(rowsOf(dir.ok("GET", "/api/tasks?box=all", nil)), "title", "Старое") {
		t.Fatal("директор не видит задачу уволенной")
	}
	// переписка: у сотрудников свои сообщения, пометка о непереносимом файле
	dm := rowsOf(emp["apply"].ok("GET", fmt.Sprintf("/api/chats/dm/%d", id["docs"]), nil))
	if len(dm) != 1 || dm[0]["body"] != "Привет" || dm[0]["read_at"] == "" {
		t.Fatalf("перенесённая переписка: %v", dm)
	}
	dm = rowsOf(emp["docs"].ok("GET", fmt.Sprintf("/api/chats/dm/%d", id["director"]), nil))
	if len(dm) != 1 || !strings.Contains(fmt.Sprint(dm[0]["body"]), "файл не перенесён: scan.pdf") || dm[0]["important"] != true {
		t.Fatalf("сообщение с файлом: %v", dm)
	}
	// лента: репост, ответ на комментарий, «нравится» только от найденных
	f := rowsOf(emp["visa"].ok("GET", "/api/feed", nil))
	if len(f) != 2 {
		t.Fatalf("лента после переноса: %v", f)
	}
	var p1 map[string]any
	for _, p := range f {
		if p["body"] == "Первая запись" {
			p1 = p
		}
		if p["body"] == "Репост" && (p["repost"] == nil || p["repost"].(map[string]any)["body"] != "Первая запись") {
			t.Errorf("репост: %v", p["repost"])
		}
	}
	if p1 == nil || num(p1["likes"]) != 1 || len(p1["comments"].([]any)) != 2 || len(p1["mentions"].([]any)) != 1 {
		t.Fatalf("запись ленты: %v", p1)
	}
	if c2 := p1["comments"].([]any)[1].(map[string]any); c2["parent_id"] == nil {
		t.Error("ответ на комментарий потерял ветку")
	}
}

func jsonDecode(res *http.Response, v any) { json.NewDecoder(res.Body).Decode(v) }
