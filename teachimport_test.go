package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"sort"
	"strings"
	"testing"
)

// importFields — как importMany, но с полями выбора администратора (choices, as_teacher).
func (c *client) importFields(path string, files map[string]string, fields map[string]string) (int, map[string]any) {
	c.t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for k, v := range fields {
		w.WriteField(k, v)
	}
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		fw, _ := w.CreateFormFile("file", n)
		fw.Write([]byte(files[n]))
	}
	w.Close()
	req, _ := http.NewRequest("POST", c.srv.URL+path, &buf)
	req.Header.Set("X-Qoldau", "1")
	req.Header.Set("Content-Type", w.FormDataContentType())
	res, err := c.h.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	var m map[string]any
	json.NewDecoder(res.Body).Decode(&m)
	return res.StatusCode, m
}

// TestTeachingImportChoices: 6 учителей, у двоих нет учеников, которые сейчас учатся (у одного свежие уроки,
// у другого — старые). Администратор в предпросмотре поправляет решение программы: выбирает учётку
// неоднозначному учителю, «учётка не нужна» одному, «завести» ушедшему, «Это учитель» продажнику, который
// ставил отметки. Владелец, ставивший отметки, учителем не становится. Перед записью — резервная копия.
// Повторный перенос ничего не удваивает.
func TestTeachingImportChoices(t *testing.T) {
	dir, _ := setupTeam(t)
	mk := func(login, name string) int64 {
		r := dir.ok("POST", "/api/users", map[string]any{"login": login, "name": name, "role": "teacher", "password": "pass-" + login + "-77"})
		return int64(r["id"].(float64))
	}
	two := mk("two", "Учитель Два")
	mk("saule1", "Сауле Аман")
	saule2 := mk("saule2", "Сауле Аманова")
	files := map[string]string{
		"user_profiles.csv": "id,full_name\nt-1,Учитель Один\nt-2,Учитель Два\nt-3,Сауле Аман\nt-4,Учитель Четыре\nt-5,Учитель Пять\nt-6,Учитель Шесть\n" +
			"u-own,Владелец Бугмашины\nu-sm,Продажник Бугмашины\n",
		"user_roles.csv": "user_id,role\nt-1,language_teacher\nt-2,language_teacher\nt-3,language_teacher\nt-4,language_teacher\nt-5,language_teacher\nt-6,language_teacher\n" +
			"u-own,owner\nu-sm,sales_manager\n",
		"language_students.csv": "id,full_name,program,start_date,teacher_user_id,archived,created_at,monthly_lesson_plan\n" +
			"s-1,Ученик Один,1+4,2026-09-01,t-1,false,2026-09-01 10:00:00+00,12\n" +
			"s-2,Ученик Два,1+4,2026-09-01,t-2,false,2026-09-01 10:00:00+00,12\n" +
			"s-3,Ученик Три,1+4,2026-09-01,t-3,false,2026-09-01 10:00:00+00,12\n" +
			"s-4,Ученик Четыре,1+4,2026-09-01,t-4,false,2026-09-01 10:00:00+00,12\n" +
			"s-5,Ученик Пять,1+4,2026-03-01,t-5,true,2026-03-01 10:00:00+00,12\n" + // ученик в архиве, но уроки свежие
			"s-6,Ученик Шесть,1+4,2026-01-01,t-6,true,2026-01-01 10:00:00+00,12\n", // ученик в архиве, уроки старые
		"language_attendance.csv": "id,student_id,lesson_date,status,created_by\n" +
			"m-1,s-1,2026-12-10,present,u-own\n" + // владелец отметил: урок учителю ученика
			"m-2,s-2,2026-12-09,present,t-2\n" +
			"m-3,s-3,2026-12-08,present,t-3\n" +
			"m-4,s-4,2026-12-07,present,u-sm\n" + // продажник отметил — по умолчанию урок учителю ученика
			"m-5,s-5,2026-11-20,present,t-5\n" +
			"m-6,s-6,2026-05-01,present,t-6\n",
	}
	send := func(fields map[string]string) map[string]any {
		t.Helper()
		code, m := dir.importFields("/api/teaching/import", files, fields)
		if code != 200 {
			t.Fatalf("перенос: %d %v", code, m)
		}
		return m
	}
	count := func(q string, args ...any) int {
		var n int
		db.QueryRow(q, args...).Scan(&n)
		return n
	}
	type tch struct {
		how     string
		user    int64
		similar int
		manual  bool
		linked  bool
	}
	teachersOf := func(m map[string]any) map[string]tch {
		out := map[string]tch{}
		for _, x := range m["teachers"].([]any) {
			v := x.(map[string]any)
			out[v["uid"].(string)] = tch{v["how"].(string), int64(v["user_id"].(float64)), len(v["similar"].([]any)), v["manual"].(bool), v["linked"].(bool)}
		}
		return out
	}
	authorsOf := func(m map[string]any) map[string]bool {
		out := map[string]bool{}
		for _, x := range m["authors"].([]any) {
			v := x.(map[string]any)
			out[v["uid"].(string)] = v["as_teacher"].(bool)
		}
		return out
	}

	users0 := count(`SELECT COUNT(*) FROM users`)
	p := send(nil)
	got := teachersOf(p)
	want := map[string]string{"t-1": "create", "t-2": "found", "t-3": "ambiguous", "t-4": "create", "t-5": "create", "t-6": "left"}
	for uid, h := range want {
		if got[uid].how != h {
			t.Errorf("%s: %q, ждали %q (%v)", uid, got[uid].how, h, got)
		}
	}
	if len(got) != 6 || got["t-2"].user != two || got["t-3"].similar != 2 {
		t.Fatalf("учителя в предпросмотре: %v", got)
	}
	if a := authorsOf(p); len(a) != 2 || a["u-own"] || a["u-sm"] {
		t.Fatalf("ставили отметки, но не учителя: %v", a)
	}
	if accs := p["accounts"].([]any); len(accs) < 3 || accs[0].(map[string]any)["role"] != "teacher" {
		t.Fatalf("учётки для выбора — сначала учителя: %v", accs)
	}
	if count(`SELECT COUNT(*) FROM users`) != users0 || count(`SELECT COUNT(*) FROM lang_students`) != 0 {
		t.Fatal("предпросмотр что-то записал")
	}

	// «Это учитель» у продажника: он среди учителей, урок, который он отметил, — ему
	asT, _ := json.Marshal([]string{"u-sm", "u-чужой"})
	p = send(map[string]string{"as_teacher": string(asT)})
	got = teachersOf(p)
	if g := got["u-sm"]; g.how != "create" || !g.manual || len(got) != 7 {
		t.Fatalf("«Это учитель» не сработал: %v", got)
	}
	if a := authorsOf(p); !a["u-sm"] || a["u-own"] {
		t.Fatalf("отметка «Это учитель» не видна в списке: %v", a)
	}
	if code, m := dir.importFields("/api/teaching/import", files, map[string]string{"choices": `{"t-1":"999999"}`}); code != 400 || !strings.Contains(fmt.Sprint(m["error"]), "не найдена") {
		t.Fatalf("выбор несуществующей учётки: %d %v", code, m)
	}

	// настоящий перенос с поправками администратора
	choices, _ := json.Marshal(map[string]string{"t-3": fmt.Sprint(saule2), "t-4": "none", "t-6": "new"})
	fields := map[string]string{"commit": "1", "choices": string(choices), "as_teacher": string(asT)}
	setSetting("last_backup", "")
	c := send(fields)
	if !c["done"].(bool) || c["backup"] != true || setting("last_backup") == "" {
		t.Fatalf("перенос не записан или без резервной копии: done=%v backup=%v", c["done"], c["backup"])
	}
	var created []string
	for _, x := range c["created"].([]any) {
		created = append(created, x.(map[string]any)["name"].(string))
	}
	sort.Strings(created)
	if fmt.Sprint(created) != "[Продажник Бугмашины Учитель Один Учитель Пять Учитель Шесть]" {
		t.Fatalf("новые учётки: %v", created)
	}
	acc := func(bm string) int64 {
		var id int64
		db.QueryRow(`SELECT id FROM users WHERE bm_uid=?`, bm).Scan(&id)
		return id
	}
	if acc("t-3") != saule2 || acc("t-2") != two || acc("t-4") != 0 || acc("u-own") != 0 {
		t.Fatalf("связи с Бугмашиной: t-3=%d (ждали %d), t-2=%d, t-4=%d, владелец=%d", acc("t-3"), saule2, acc("t-2"), acc("t-4"), acc("u-own"))
	}
	studTeacher := func(name string) (int64, string) {
		var tid int64
		var ext string
		db.QueryRow(`SELECT COALESCE(teacher_id,0),ext_teacher FROM lang_students WHERE name=?`, name).Scan(&tid, &ext)
		return tid, ext
	}
	if tid, _ := studTeacher("Ученик Три"); tid != saule2 {
		t.Errorf("ученик неоднозначного учителя не у выбранной учётки: %d", tid)
	}
	if tid, ext := studTeacher("Ученик Четыре"); tid != 0 || ext != "Учитель Четыре" {
		t.Errorf("«учётка не нужна»: ученик должен остаться с ФИО из Бугмашины: %d %q", tid, ext)
	}
	markTeacher := func(ext string) int64 {
		var id int64
		db.QueryRow(`SELECT COALESCE(teacher_id,0) FROM lang_marks WHERE ext_id=?`, ext).Scan(&id)
		return id
	}
	if markTeacher("m-1") != acc("t-1") || markTeacher("m-4") != acc("u-sm") || markTeacher("m-6") != acc("t-6") || acc("t-6") == 0 {
		t.Errorf("кому засчитаны уроки: m-1=%d (учитель %d), m-4=%d (продажник %d), m-6=%d (ушедший %d)",
			markTeacher("m-1"), acc("t-1"), markTeacher("m-4"), acc("u-sm"), markTeacher("m-6"), acc("t-6"))
	}

	// повтор с теми же поправками: ничего нового и без дублей
	again := send(fields)
	for _, k := range []string{"students_new", "marks_new", "students_fixed", "marks_fixed", "reports_new"} {
		if again[k].(float64) != 0 {
			t.Errorf("повторный перенос: %s = %v", k, again[k])
		}
	}
	if len(again["created"].([]any)) != 0 || count(`SELECT COUNT(*) FROM lang_students`) != 6 || count(`SELECT COUNT(*) FROM lang_marks`) != 6 {
		t.Fatalf("повторный перенос удвоил: учёток %v, учеников %d, уроков %d", again["created"], count(`SELECT COUNT(*) FROM lang_students`), count(`SELECT COUNT(*) FROM lang_marks`))
	}
	got = teachersOf(again)
	for _, uid := range []string{"t-1", "t-3", "t-5", "t-6", "u-sm"} {
		if got[uid].how != "found" || !got[uid].linked {
			t.Errorf("повтор не узнал %s по номеру входа: %v", uid, got[uid])
		}
	}
	if got["t-4"].how != "none" || count(`SELECT COUNT(*) FROM users WHERE bm_uid='t-6'`) != 1 {
		t.Errorf("повтор с «Завести учётку» у связанного учителя завёл вторую: t-4=%v, учёток t-6: %d", got["t-4"], count(`SELECT COUNT(*) FROM users WHERE bm_uid='t-6'`))
	}
}

// TestTeachingImportTeachers: перенос обучения из Бугмашины узнаёт учителя по номеру входа, а не только по ФИО;
// нынешнему учителю без учётки заводит её сам; ушедшему — нет; урок засчитывает тому, кто его провёл;
// уже перенесённым раньше ученикам и урокам дописывает учителя; отметки из Qoldau не трогает.
func TestTeachingImportTeachers(t *testing.T) {
	dir, _ := setupTeam(t)
	mk := func(login, name string) int64 {
		r := dir.ok("POST", "/api/users", map[string]any{"login": login, "name": name, "role": "teacher", "password": "pass-" + login + "-77"})
		return int64(r["id"].(float64))
	}
	aig := mk("aig", "Айгерим Тестовна") // в Бугмашине она «Айгерим Лауши»: узнаётся по карточке сотрудника
	mk("saule1", "Сауле Аман")
	mk("saule2", "Сауле Аманова") // две похожие учётки: «Сауле Аман» из Бугмашины не назначается сам
	db.Exec(`INSERT INTO sp_staff(ext_id,user_id,name,position,kind,rule,created_at,updated_at) VALUES('emp-2',?,'Айгерим Лауши','Учитель','manager','{}',?,?)`, aig, nowS(), nowS())
	db.Exec(`INSERT INTO sp_staff(ext_id,name,position,kind,salary,rule,created_at,updated_at) VALUES('emp-3','Пробная Лаоши','Учитель','manager',140000,'{}',?,?)`, nowS(), nowS())
	// прошлый перенос: ученик и урок уже в Qoldau, но без учителя (его учётки тогда не было)
	res, _ := db.Exec(`INSERT INTO lang_students(name,program,ext_teacher,ext_id,plan,created_at,updated_at) VALUES('Ученик Первый','4+1','Пробная Лаоши','s-1',12,?,?)`, nowS(), nowS())
	s1, _ := res.LastInsertId()
	db.Exec(`INSERT INTO lang_marks(ext_id,student_id,day,status,created_at,updated_at) VALUES('m-6',?,'2026-11-03','present',?,?)`, s1, nowS(), nowS())
	db.Exec(`INSERT INTO lang_marks(ext_id,student_id,day,status,created_at,updated_at) VALUES('',?,'2026-11-05','absent',?,?)`, s1, nowS(), nowS()) // поставили уже в Qoldau

	files := map[string]string{
		"user_profiles.csv": "id,email,full_name\nu-2,a2@example.com,Айгерим Лауши\nu-3,b3@example.com,Пробная Лаоши\nu-4,c4@example.com,Старый Учитель\n" +
			"u-5,d5@example.com,Сауле Аман\nu-boss,boss@example.com,Директор Бугмашины\n",
		"employees.csv": "id,company_id,iin,name,position,salary,hire_date,department_id,bonus_rule,created_at,updated_at,user_id,salary_from\n" +
			"emp-2,,990101300123,Айгерим Лауши,Учитель,150000,,,,,,u-2,\nemp-3,,990202400456,Пробная Лаоши,Учитель,140000,,,,,,u-3,\n",
		"user_roles.csv": "id,user_id,role\nr-1,u-boss,owner\nr-2,u-3,language_teacher\n",
		"language_students.csv": "id,full_name,phone,parent_name,parent_phone,program,source_lead_id,source_client_key,start_date,end_date,schedule_note,level,notes,teacher_user_id,archived,created_by,created_at,updated_at,monthly_lesson_plan\n" +
			"s-1,Ученик Первый,,,,1+4,,,2026-09-01,,Пн/Ср 18:00,HSK1,,u-3,false,u-boss,2026-09-01 10:00:00+00,,12\n" +
			"s-2,Ученик Второй,,,,1+4,,,2026-09-01,,,HSK1,,u-3,false,u-boss,2026-09-01 10:00:00+00,,12\n" +
			"s-3,Ученик Третий,,,,1+4,,,2026-03-01,2026-06-30,,HSK1,,u-4,true,u-boss,2026-03-01 10:00:00+00,,12\n" +
			"s-4,Ученик Четвёртый,,,,1+4,,,2026-10-01,,,HSK2,,u-5,false,u-boss,2026-10-01 10:00:00+00,,12\n",
		"language_student_teacher_log.csv": "id,student_id,previous_teacher_user_id,new_teacher_user_id,previous_teacher_name,new_teacher_name,changed_by,changed_by_name,changed_by_email,reason,created_at\n" +
			"l-1,s-2,u-2,u-3,Айгерим Лауши,Пробная Лаоши,u-boss,Директор Бугмашины,boss@example.com,Переход,2026-10-15 09:00:00+00\n",
		"language_attendance.csv": "id,student_id,lesson_id,lesson_date,status,score,homework_done,notes,created_by,created_at,updated_at\n" +
			"m-1,s-2,,2026-10-01,present,8,true,,u-boss,,\n" + // директор отметил: учителю ученика в тот день (до перехода — Айгерим)
			"m-2,s-2,,2026-10-20,present,,,,u-boss,,\n" + // после перехода — Пробная
			"m-3,s-1,,2026-11-02,late,,,,u-2,,\n" + // Айгерим заменяла: урок ей, хотя ученик у Пробная
			"m-4,s-3,,2026-06-01,absent,,,,u-4,,\n" + // ушедший учитель: учётки нет
			"m-5,s-4,,2026-11-10,present,,,,u-boss,,\n" + // учитель неоднозначный: без учителя
			"m-6,s-1,,2026-11-03,present,,,,u-3,,\n" + // уже перенесён раньше без учителя
			"m-7,s-1,,2026-11-05,present,,,,u-boss,,\n", // в этот день в Qoldau уже своя отметка
		"language_student_reports.csv": "id,student_id,period_start,period_end,attendance_summary,achievements,weaknesses,behavior,recommendations,overall_score,created_by,created_at,updated_at\n" +
			"rep-1,s-1,2026-11-01,2026-11-30,Ходит,Тоны,,,,8,u-3,2026-11-30 10:00:00+00,\n",
	}
	send := func(commit bool) map[string]any {
		code, m := dir.importMany("/api/teaching/import", files, commit)
		if code != 200 {
			t.Fatalf("перенос: %d %v", code, m)
		}
		return m
	}
	count := func(q string, args ...any) int {
		var n int
		db.QueryRow(q, args...).Scan(&n)
		return n
	}
	users0 := count(`SELECT COUNT(*) FROM users`)
	p := send(false)
	if count(`SELECT COUNT(*) FROM users`) != users0 || count(`SELECT COUNT(*) FROM lang_marks`) != 2 || count(`SELECT COUNT(*) FROM lang_students`) != 1 {
		t.Fatal("предпросмотр что-то записал")
	}
	how := map[string]string{}
	for _, x := range p["teachers"].([]any) {
		m := x.(map[string]any)
		how[m["name"].(string)] = m["how"].(string) + " " + m["user"].(string)
	}
	want := map[string]string{"Айгерим Лауши": "found Айгерим Тестовна", "Пробная Лаоши": "create Пробная Лаоши", "Старый Учитель": "left ", "Сауле Аман": "ambiguous "}
	if fmt.Sprint(how) != fmt.Sprint(want) {
		t.Fatalf("учителя в предпросмотре:\n%v\nждали\n%v", how, want)
	}
	if cr := p["created"].([]any); len(cr) != 1 || cr[0].(map[string]any)["password"] != "" {
		t.Fatalf("предпросмотр показывает пароль или не те учётки: %v", cr)
	}

	c := send(true)
	if !c["done"].(bool) {
		t.Fatalf("перенос не записан: %v", c)
	}
	num := func(k string) int { return int(c[k].(float64)) }
	if num("marks") != 7 || num("marks_new") != 5 || num("marks_fixed") != 1 || num("marks_kept") != 1 || num("marks_by_author") != 2 || num("marks_by_student") != 2 ||
		num("marks_no_teacher") != 2 || num("students_new") != 3 || num("students_fixed") != 1 || num("reports_new") != 1 {
		t.Fatalf("цифры переноса: %v", c)
	}
	cr := c["created"].([]any)
	if len(cr) != 1 {
		t.Fatalf("новые учётки: %v", cr)
	}
	nc := cr[0].(map[string]any)
	var bot int64
	var role, bm string
	db.QueryRow(`SELECT id,role,bm_uid FROM users WHERE login=?`, nc["login"]).Scan(&bot, &role, &bm)
	if bot == 0 || role != "teacher" || bm != "u-3" || nc["name"] != "Пробная Лаоши" || len(nc["password"].(string)) < 8 {
		t.Fatalf("новая учётка учителя: %v / %d %s %s", nc, bot, role, bm)
	}
	if count(`SELECT COUNT(*) FROM sp_staff WHERE ext_id='emp-3' AND user_id=?`, bot) != 1 {
		t.Error("карточка сотрудника из Бугмашины не привязана к новой учётке")
	}
	tc := newClient(t, dir.srv)
	tc.ok("POST", "/api/login", map[string]string{"login": nc["login"].(string), "password": nc["password"].(string)})

	teacherOf := func(ext string) int64 {
		var id int64
		db.QueryRow(`SELECT COALESCE(teacher_id,0) FROM lang_marks WHERE ext_id=?`, ext).Scan(&id)
		return id
	}
	for ext, want := range map[string]int64{"m-1": aig, "m-2": bot, "m-3": aig, "m-4": 0, "m-5": 0, "m-6": bot} {
		if got := teacherOf(ext); got != want {
			t.Errorf("урок %s засчитан %d, а провёл %d", ext, got, want)
		}
	}
	if count(`SELECT COUNT(*) FROM lang_marks WHERE student_id=? AND day='2026-11-05' AND status='absent' AND ext_id=''`, s1) != 1 {
		t.Error("отметку, поставленную в Qoldau, перенос заменил")
	}
	if count(`SELECT COUNT(*) FROM lang_marks WHERE ext_id='m-3' AND by_user=?`, aig) != 1 {
		t.Error("не записано, кто поставил отметку")
	}
	stud := func(name string) (int64, string) {
		var tid int64
		var ext string
		db.QueryRow(`SELECT COALESCE(teacher_id,0),ext_teacher FROM lang_students WHERE name=?`, name).Scan(&tid, &ext)
		return tid, ext
	}
	for name, want := range map[string]string{"Ученик Первый": fmt.Sprint(bot, " "), "Ученик Второй": fmt.Sprint(bot, " "), "Ученик Третий": "0 Старый Учитель", "Ученик Четвёртый": "0 Сауле Аман"} {
		if tid, ext := stud(name); fmt.Sprint(tid, " ", ext) != want {
			t.Errorf("%s: учитель %d «%s», ждали %s", name, tid, ext, want)
		}
	}
	if count(`SELECT COUNT(*) FROM lang_reports WHERE ext_id='rep-1' AND author_id=?`, bot) != 1 {
		t.Error("автор отчёта не связан с учёткой")
	}
	if teacherLessonCredits(aig, "2026-10") != 1 || teacherLessonCredits(bot, "2026-10") != 1 {
		t.Errorf("кредиты за октябрь: Айгерим %d, Пробная %d", teacherLessonCredits(aig, "2026-10"), teacherLessonCredits(bot, "2026-10"))
	}
	// ИИН, оклады и почта из Бугмашины никуда не записаны и в ответе их нет
	if count(`SELECT COUNT(*) FROM users WHERE (name||login||email||phone) LIKE '%9901%' OR (name||login) LIKE '%@%'`) != 0 {
		t.Error("в учётки попал ИИН или почта")
	}
	if b := fmt.Sprint(c); strings.Contains(b, "@") || strings.Contains(b, "990101") {
		t.Error("в ответе переноса видна почта или ИИН")
	}

	// повтор: ничего нового, Пробная узнаётся по номеру входа, пароль больше не показывается
	again := send(true)
	if len(again["created"].([]any)) != 0 || again["marks_new"].(float64) != 0 || again["marks_fixed"].(float64) != 0 || again["students_new"].(float64) != 0 ||
		again["students_fixed"].(float64) != 0 || again["reports_new"].(float64) != 0 {
		t.Fatalf("повторный перенос: %v", again)
	}
	for _, x := range again["teachers"].([]any) {
		if m := x.(map[string]any); m["name"] == "Пробная Лаоши" && m["how"] != "found" {
			t.Fatalf("повтор не узнал учителя по номеру входа: %v", m)
		}
	}
}
