package main

import (
	"fmt"
	"strings"
	"testing"
)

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
