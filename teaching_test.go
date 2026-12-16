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
	"time"
)

// teachTeam: директор, сотрудники этапов и два учителя.
func teachTeam(t *testing.T) (dir *client, emp map[string]*client, t1, t2 *client, t1id, t2id int64) {
	dir, emp = setupTeam(t)
	mk := func(login, name string) (*client, int64) {
		r := dir.ok("POST", "/api/users", map[string]any{"login": login, "name": name, "role": "teacher", "password": "pass-" + login + "-77"})
		c := newClient(t, dir.srv)
		c.ok("POST", "/api/login", map[string]string{"login": login, "password": "pass-" + login + "-77"})
		return c, int64(r["id"].(float64))
	}
	t1, t1id = mk("alt", "Гульнар Тестова")
	t2, t2id = mk("dina", "Дина Примерова")
	return
}

// прошлый месяц: все его дни уже прошли, и учитель ещё может их отмечать
func teachPrevMonth() (string, func(int) string) {
	n := time.Now()
	m := time.Date(n.Year(), n.Month()-1, 1, 0, 0, 0, 0, time.Local).Format("2006-01")
	return m, func(d int) string { return fmt.Sprintf("%s-%02d", m, d) }
}

func teachList(c *client, q string) map[string]any { return c.ok("GET", "/api/teaching?"+q, nil) }

func studentsOf(m map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, x := range m["students"].([]any) {
		s := x.(map[string]any)
		out[s["name"].(string)] = s
	}
	return out
}

func idOf(m map[string]any) int64 { return int64(m["id"].(float64)) }

func TestTeachingAccess(t *testing.T) {
	dir, emp, t1, t2, t1id, _ := teachTeam(t)
	// сотрудник отдела исполнения в раздел не попадает
	emp["docs"].no("GET", "/api/teaching", nil)
	emp["visa"].no("POST", "/api/teaching/students", map[string]any{"name": "Чужой"})
	// учитель заводит ученика на себя
	sid := idOf(t1.ok("POST", "/api/teaching/students", map[string]any{"name": "Айгерим Сапарова", "phone": "+77000000011", "teacher_id": 999}))
	s := studentsOf(teachList(t1, ""))["Айгерим Сапарова"]
	if s == nil || int64(s["teacher_id"].(float64)) != t1id || s["program"] != "4+1" {
		t.Fatalf("ученик должен быть у создавшего учителя, программа 4+1: %v", s)
	}
	// второй учитель его не видит и ничего не может сделать
	if len(teachList(t2, "")["students"].([]any)) != 0 {
		t.Fatal("учитель видит чужих учеников")
	}
	_, pm := teachPrevMonth()
	t2.no("GET", fmt.Sprintf("/api/teaching/students/%d", sid), nil)
	t2.no("PATCH", fmt.Sprintf("/api/teaching/students/%d", sid), map[string]any{"name": "x"})
	t2.no("POST", "/api/teaching/marks", map[string]any{"student_id": sid, "day": pm(3), "status": "present"})
	t2.no("POST", fmt.Sprintf("/api/teaching/students/%d/reports", sid), map[string]any{"period_start": pm(1), "period_end": pm(28), "summary": "x"})
	t2.no("POST", "/api/teaching/archive", map[string]any{"ids": []int64{sid}, "archived": true})
	// директорские действия учителю закрыты
	for _, p := range []string{"/api/teaching/credits", "/api/teaching/export"} {
		t1.no("GET", p, nil)
	}
	t1.no("POST", "/api/teaching/assign", map[string]any{"ids": []int64{sid}, "teacher_id": t1id})
	t1.no("DELETE", fmt.Sprintf("/api/teaching/students/%d", sid), nil)
	t1.no("POST", "/api/teaching/rate", map[string]any{"rate": 5000})
	code, _ := t1.importTo("/api/teaching/import", "language_students.csv", []byte("id,full_name\n1,x\n"), true)
	if code != 403 {
		t.Fatalf("перенос учителю должен быть закрыт, код %d", code)
	}
	// директор видит всех
	if studentsOf(teachList(dir, ""))["Айгерим Сапарова"] == nil {
		t.Fatal("директор должен видеть всех учеников")
	}
	// учитель не может поднять себе план уроков (это деньги)
	t1.ok("PATCH", fmt.Sprintf("/api/teaching/students/%d", sid), map[string]any{"plan": 40, "level": "HSK2"})
	s = t1.ok("GET", fmt.Sprintf("/api/teaching/students/%d", sid), nil)["student"].(map[string]any)
	if s["plan"].(float64) != 12 || s["level"] != "HSK2" {
		t.Fatalf("план меняет только директор: %v", s)
	}
	// журнал действий: открытие карточки записано с именем ученика
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM audit WHERE action='Открыл карточку ученика (обучение)' AND detail='Айгерим Сапарова'`).Scan(&n)
	if n == 0 {
		t.Fatal("открытие карточки ученика не попало в журнал")
	}
}

func TestTeachingMarksAndRisk(t *testing.T) {
	dir, _, t1, _, t1id, _ := teachTeam(t)
	m, pm := teachPrevMonth()
	a := idOf(dir.ok("POST", "/api/teaching/students", map[string]any{"name": "Арман Ахметов", "teacher_id": t1id}))
	b := idOf(dir.ok("POST", "/api/teaching/students", map[string]any{"name": "Бекзат Нурланов", "teacher_id": t1id}))
	// проверки отметки
	tomorrow := time.Now().AddDate(0, 0, 1).Format("2006-01-02")
	if e := t1.no("POST", "/api/teaching/marks", map[string]any{"student_id": a, "day": tomorrow, "status": "present"}); !strings.Contains(e, "будущем") {
		t.Fatalf("урок в будущем: %q", e)
	}
	old := time.Now().AddDate(0, -3, 0).Format("2006-01-02")
	t1.no("POST", "/api/teaching/marks", map[string]any{"student_id": a, "day": old, "status": "present"})
	dir.ok("POST", "/api/teaching/marks", map[string]any{"student_id": a, "day": old, "status": "present"}) // директор может исправить закрытый месяц
	t1.no("POST", "/api/teaching/marks", map[string]any{"student_id": a, "day": pm(2), "score": 11})
	t1.no("POST", "/api/teaching/marks", map[string]any{"student_id": a, "day": pm(2), "status": "sleep"})
	// у Армана три урока без оценок, всё посетил, ДЗ сделано — «стабильно» (в Бугмашине был бы «требует внимания»)
	for d := 1; d <= 3; d++ {
		mk := t1.ok("POST", "/api/teaching/marks", map[string]any{"student_id": a, "day": pm(d), "status": "present", "homework": true, "topic": "Урок " + fmt.Sprint(d)})
		if mk["topic"] != "Урок "+fmt.Sprint(d) {
			t.Fatalf("тема урока не сохранилась: %v", mk)
		}
	}
	// поправка: только оценка, статус остаётся
	mk := t1.ok("POST", "/api/teaching/marks", map[string]any{"student_id": a, "day": pm(3), "score": 9})
	if mk["status"] != "present" || mk["score"].(float64) != 9 {
		t.Fatalf("поправка оценки сломала отметку: %v", mk)
	}
	// у Бекзата три пропуска подряд — «критично»
	for d := 1; d <= 3; d++ {
		t1.ok("POST", "/api/teaching/marks", map[string]any{"student_id": b, "day": pm(d), "status": "absent"})
	}
	ss := studentsOf(teachList(t1, "period="+m))
	if ss["Арман Ахметов"]["risk"] != "stable" || ss["Бекзат Нурланов"]["risk"] != "critical" {
		t.Fatalf("риски: %v / %v", ss["Арман Ахметов"]["risk"], ss["Бекзат Нурланов"]["risk"])
	}
	st := ss["Арман Ахметов"]["stats"].(map[string]any)
	if st["total"].(float64) != 3 || st["att"].(float64) != 100 || st["avg"].(float64) != 9 || st["hw"].(float64) != 100 {
		t.Fatalf("показатели Армана: %v", st)
	}
	// месяц без уроков — «нет данных», а не старые оценки
	empty := time.Now().AddDate(0, -6, 0).Format("2006-01")
	if studentsOf(teachList(t1, "period="+empty))["Арман Ахметов"]["risk"] != "nodata" {
		t.Fatal("пустой месяц должен быть «нет данных»")
	}
	// за всё время — 4 урока (включая исправленный директором)
	if studentsOf(teachList(t1, "period=all"))["Арман Ахметов"]["stats"].(map[string]any)["total"].(float64) != 4 {
		t.Fatal("за всё время должно быть 4 урока")
	}
	// снять отметку
	t1.ok("POST", "/api/teaching/marks/clear", map[string]any{"student_id": b, "day": pm(3)})
	if studentsOf(teachList(t1, "period="+m))["Бекзат Нурланов"]["stats"].(map[string]any)["total"].(float64) != 2 {
		t.Fatal("отметка не снялась")
	}
	// в журнале — кто, кому и какой урок отметил
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM audit WHERE action='Отметил урок' AND detail LIKE 'Арман Ахметов%'`).Scan(&n)
	if n == 0 {
		t.Fatal("отметка урока не попала в журнал")
	}
	// архивного ученика не отмечают
	t1.ok("POST", "/api/teaching/archive", map[string]any{"ids": []int64{b}, "archived": true})
	t1.no("POST", "/api/teaching/marks", map[string]any{"student_id": b, "day": pm(5), "status": "present"})
}

func TestTeachingCredits(t *testing.T) {
	dir, _, t1, t2, t1id, t2id := teachTeam(t)
	m, pm := teachPrevMonth()
	a := idOf(dir.ok("POST", "/api/teaching/students", map[string]any{"name": "Асель", "teacher_id": t1id}))
	b := idOf(dir.ok("POST", "/api/teaching/students", map[string]any{"name": "Болат", "teacher_id": t1id, "plan": 2}))
	// Асель: два урока у первого учителя, потом её передали второму, он провёл один урок
	t1.ok("POST", "/api/teaching/marks", map[string]any{"student_id": a, "day": pm(1), "status": "present"})
	t1.ok("POST", "/api/teaching/marks", map[string]any{"student_id": a, "day": pm(2), "status": "absent"}) // прогул — тоже урок
	dir.ok("POST", "/api/teaching/assign", map[string]any{"ids": []int64{a}, "teacher_id": t2id, "reason": "Отпуск"})
	t2.ok("POST", "/api/teaching/marks", map[string]any{"student_id": a, "day": pm(3), "status": "late"})
	// Болат: план 2 урока, проведено 3 — в зачёт только 2 (недобор сгорает, перебор не платится)
	for d := 1; d <= 3; d++ {
		t1.ok("POST", "/api/teaching/marks", map[string]any{"student_id": b, "day": pm(d), "status": "present"})
	}
	if c := teacherLessonCredits(t1id, m); c != 4 {
		t.Fatalf("первый учитель: 2 урока Асели + 2 урока Болата = 4, а вышло %d", c)
	}
	if c := teacherLessonCredits(t2id, m); c != 1 {
		t.Fatalf("второй учитель: 1 урок Асели, а вышло %d", c)
	}
	cr := dir.ok("GET", "/api/teaching/credits?month="+m, nil)
	if cr["rate"].(float64) != teachRate {
		t.Fatalf("ставка по умолчанию: %v", cr["rate"])
	}
	dir.ok("POST", "/api/teaching/rate", map[string]any{"rate": 1500})
	cr = dir.ok("GET", "/api/teaching/credits?month="+m, nil)
	for _, x := range cr["teachers"].([]any) {
		tt := x.(map[string]any)
		if int64(tt["id"].(float64)) == t1id && tt["amount"].(float64) != 6000 {
			t.Fatalf("4 урока × 1500 = 6000, а вышло %v", tt["amount"])
		}
	}
	// учитель видит свои кредиты, но не деньги
	d := teachList(t1, "period="+m)
	if d["credits"].(map[string]any)[fmt.Sprint(t1id)].(float64) != 4 || d["rate"] != nil {
		t.Fatalf("учитель должен видеть только своё число уроков: %v / %v", d["credits"], d["rate"])
	}
	// журнал смены учителя записан сервером
	card := dir.ok("GET", fmt.Sprintf("/api/teaching/students/%d", a), nil)
	lg := card["log"].([]any)
	if len(lg) != 1 || lg[0].(map[string]any)["old_teacher"] != "Гульнар Тестова" || lg[0].(map[string]any)["new_teacher"] != "Дина Примерова" || lg[0].(map[string]any)["reason"] != "Отпуск" {
		t.Fatalf("журнал смены учителя: %v", lg)
	}
	// первый учитель Асель больше не видит
	if studentsOf(teachList(t1, ""))["Асель"] != nil {
		t.Fatal("переданный ученик остался у прежнего учителя")
	}
}

func TestTeachingGroupsAndBulk(t *testing.T) {
	dir, _, t1, t2, t1id, t2id := teachTeam(t)
	_, pm := teachPrevMonth()
	g := idOf(dir.ok("POST", "/api/teaching/groups", map[string]any{"name": "HSK1 вечер", "teacher_id": t1id, "schedule": "Пн/Ср/Пт 18:00"}))
	// ученики без учителя при записи в группу переходят к её учителю
	for _, n := range []string{"Дана", "Ерлан", "Жанна"} {
		dir.ok("POST", "/api/teaching/students", map[string]any{"name": n, "group_id": g})
	}
	ss := studentsOf(teachList(t1, ""))
	if len(ss) != 3 || ss["Дана"]["group"] != "HSK1 вечер" {
		t.Fatalf("ученики группы должны быть у её учителя: %v", ss)
	}
	// второй учитель чужую группу не видит и не отмечает
	t2.no("GET", fmt.Sprintf("/api/teaching/groups/%d", g), nil)
	t2.no("POST", "/api/teaching/marks/bulk", map[string]any{"group_id": g, "from": pm(4), "status": "present"})
	// урок группы: одна кнопка на всех
	r := t1.ok("POST", "/api/teaching/marks/bulk", map[string]any{"group_id": g, "from": pm(4), "status": "present", "topic": "Иероглифы 1–20"})
	if r["added"].(float64) != 3 {
		t.Fatalf("должно добавиться 3 отметки: %v", r)
	}
	r = t1.ok("POST", "/api/teaching/marks/bulk", map[string]any{"group_id": g, "from": pm(4), "status": "present"})
	if r["added"].(float64) != 0 || r["changed"].(float64) != 0 {
		t.Fatalf("повтор не должен ничего менять: %v", r)
	}
	r = t1.ok("POST", "/api/teaching/marks/bulk", map[string]any{"group_id": g, "from": pm(4), "status": "absent", "overwrite": true})
	if r["changed"].(float64) != 3 {
		t.Fatalf("перезапись должна изменить 3 отметки: %v", r)
	}
	gr := t1.ok("GET", fmt.Sprintf("/api/teaching/groups/%d?period=all", g), nil)
	ls := gr["lessons"].([]any)
	if len(ls) != 1 || ls[0].(map[string]any)["topic"] != "Иероглифы 1–20" || ls[0].(map[string]any)["absent"].(float64) != 3 {
		t.Fatalf("уроки группы: %v", ls)
	}
	// смена учителя группы переводит всех её учеников
	dir.ok("PATCH", fmt.Sprintf("/api/teaching/groups/%d", g), map[string]any{"teacher_id": t2id})
	if len(teachList(t2, "")["students"].([]any)) != 3 || len(teachList(t1, "")["students"].([]any)) != 0 {
		t.Fatal("ученики не перешли к новому учителю группы")
	}
	card := t2.ok("GET", fmt.Sprintf("/api/teaching/students/%d", idOf(studentsOf(teachList(t2, ""))["Дана"])), nil)
	if lg := card["log"].([]any); len(lg) != 1 || !strings.Contains(lg[0].(map[string]any)["reason"].(string), "HSK1 вечер") {
		t.Fatalf("смена учителя группы должна попасть в журнал ученика: %v", lg)
	}
	// в группе один учитель: ученик, переданный другому учителю, выходит из группы
	ss = studentsOf(teachList(dir, ""))
	dir.ok("POST", "/api/teaching/assign", map[string]any{"ids": []int64{idOf(ss["Дана"])}, "teacher_id": t1id})
	if s := studentsOf(teachList(dir, ""))["Дана"]; s["group_id"] != nil || int64(s["teacher_id"].(float64)) != t1id {
		t.Fatalf("переданный ученик должен выйти из группы прежнего учителя: %v", s)
	}
	if e := dir.no("PATCH", fmt.Sprintf("/api/teaching/students/%d", idOf(ss["Ерлан"])), map[string]any{"teacher_id": t1id, "group_id": g}); !strings.Contains(e, "другой учитель") {
		t.Fatalf("ученик не может быть в группе чужого учителя: %q", e)
	}
	dir.ok("PATCH", fmt.Sprintf("/api/teaching/students/%d", idOf(ss["Ерлан"])), map[string]any{"teacher_id": t1id})
	if s := studentsOf(teachList(dir, ""))["Ерлан"]; s["group_id"] != nil {
		t.Fatalf("смена учителя в карточке тоже выводит из группы: %v", s)
	}
	// закрытый месяц учитель массово не отмечает, директор — может (до двух месяцев за раз)
	far := time.Now().AddDate(0, -3, 0).Format("2006-01-02")
	t2.no("POST", "/api/teaching/marks/bulk", map[string]any{"group_id": g, "from": far, "to": far})
	dir.ok("POST", "/api/teaching/marks/bulk", map[string]any{"group_id": g, "from": far, "to": far})
	if e := dir.no("POST", "/api/teaching/marks/bulk", map[string]any{"group_id": g, "from": time.Now().AddDate(0, -4, 0).Format("2006-01-02"), "to": pm(1)}); !strings.Contains(e, "двух месяцев") {
		t.Fatalf("длинный период: %q", e)
	}
}

func TestTeachingReports(t *testing.T) {
	dir, _, t1, _, t1id, _ := teachTeam(t)
	_, pm := teachPrevMonth()
	sid := idOf(dir.ok("POST", "/api/teaching/students", map[string]any{"name": "Зарина", "teacher_id": t1id}))
	t1.no("POST", fmt.Sprintf("/api/teaching/students/%d/reports", sid), map[string]any{"period_start": pm(1), "period_end": pm(28)})
	t1.no("POST", fmt.Sprintf("/api/teaching/students/%d/reports", sid), map[string]any{"period_start": pm(28), "period_end": pm(1), "summary": "x"})
	t1.no("POST", fmt.Sprintf("/api/teaching/students/%d/reports", sid), map[string]any{"period_start": pm(1), "period_end": pm(28), "score": 12})
	rid := idOf(t1.ok("POST", fmt.Sprintf("/api/teaching/students/%d/reports", sid), map[string]any{"period_start": pm(1), "period_end": pm(28), "achievements": "Выучила 200 иероглифов", "score": 8}))
	did := idOf(dir.ok("POST", fmt.Sprintf("/api/teaching/students/%d/reports", sid), map[string]any{"period_start": pm(1), "period_end": pm(28), "behavior": "Хорошее"}))
	card := t1.ok("GET", fmt.Sprintf("/api/teaching/students/%d", sid), nil)
	if len(card["reports"].([]any)) != 2 {
		t.Fatalf("отчётов должно быть 2: %v", card["reports"])
	}
	t1.no("DELETE", fmt.Sprintf("/api/teaching/reports/%d", did), nil) // отчёт директора учитель не удаляет
	t1.ok("DELETE", fmt.Sprintf("/api/teaching/reports/%d", rid), nil)
	dir.ok("DELETE", fmt.Sprintf("/api/teaching/reports/%d", did), nil)
}

func TestTeachingFromDeals(t *testing.T) {
	dir, _, _, _, t1id, _ := teachTeam(t)
	dir.ok("POST", "/api/deals", map[string]any{"client": "Ильяс Каримов", "program": "4+1", "date": todayS(), "amount": 900000, "phone": "+77000000016"})
	dir.ok("POST", "/api/deals", map[string]any{"client": "Мадина Ахмет", "program": "6+6", "date": todayS(), "amount": 900000})
	db.Exec(`INSERT INTO deals(client,program,date,amount,created_at,updated_at) VALUES('Старый Ученик','4+1','2023-01-10',100,?,?)`, nowS(), nowS())
	ss := studentsOf(teachList(dir, ""))
	s := ss["Ильяс Каримов"]
	if s == nil || s["teacher_id"] != nil || s["deal_id"] == nil || s["phone"] != "+77000000016" || !s["auto"].(bool) {
		t.Fatalf("из сделки 4+1 должен появиться ученик без учителя: %v", s)
	}
	if ss["Мадина Ахмет"] != nil {
		t.Fatal("сделка 6+6 — не ученик языковой школы")
	}
	if o := ss["Старый Ученик"]; o == nil || !o["archived"].(bool) {
		t.Fatalf("давно закончившийся ученик должен сразу попасть в архив: %v", o)
	}
	if teachList(dir, "")["tiles"].(map[string]any)["unassigned"].(float64) != 1 {
		t.Fatal("в плитке «Без учителя» должен быть 1 ученик")
	}
	// повторное открытие не плодит дублей; удалённый ученик заново не появляется
	teachList(dir, "")
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM lang_students WHERE name='Ильяс Каримов'`).Scan(&n)
	if n != 1 {
		t.Fatalf("дубль ученика из сделки: %d", n)
	}
	dir.ok("DELETE", fmt.Sprintf("/api/teaching/students/%d", idOf(s)), nil)
	if studentsOf(teachList(dir, ""))["Ильяс Каримов"] != nil {
		t.Fatal("удалённый ученик вернулся")
	}
	// назначение учителя директором
	sid := idOf(dir.ok("POST", "/api/teaching/students", map[string]any{"name": "Нурлан"}))
	dir.no("POST", "/api/teaching/assign", map[string]any{"ids": []int64{sid}, "teacher_id": 1}) // директор — не учитель
	dir.ok("POST", "/api/teaching/assign", map[string]any{"ids": []int64{sid}, "teacher_id": t1id})
	if studentsOf(teachList(dir, ""))["Нурлан"]["teacher"] != "Гульнар Тестова" {
		t.Fatal("учитель не назначен")
	}
}

func TestTeachingImport(t *testing.T) {
	dir, _, t1, _, t1id, _ := teachTeam(t)
	// сделка из Бугмашины уже в Qoldau, и из неё уже заведён ученик (до переноса обучения)
	db.Exec(`INSERT INTO deals(ext_id,client,program,date,amount,created_at,updated_at) VALUES('sale-1','Олжас Серик','4+1',?,100,?,?)`, todayS(), nowS(), nowS())
	teachList(dir, "")
	_, pm := teachPrevMonth()
	profiles := "id,email,full_name\nu-alt,teacher1@example.com,Гульнар Тестова\nu-old,old@example.com,Ушедший Учитель\n"
	students := "id,full_name,phone,parent_name,parent_phone,program,source_lead_id,source_client_key,start_date,end_date,schedule_note,level,notes,teacher_user_id,archived,created_by,created_at,updated_at,monthly_lesson_plan\n" +
		"st-1,Олжас Серик,+7701,Мама,+7702,1+4,,sale-1,2026-07-01,2027-01-01,Пн/Ср 18:00,HSK2,,u-alt,false,,2026-07-01 10:00:00+00,,12\n" +
		"st-2,Перизат Ким,,,,1+4,,sale-x,2026-07-01,,,HSK1,\"заметка, с запятой\",u-old,false,,2026-07-02 10:00:00+00,,8\n"
	att := "id,student_id,lesson_id,lesson_date,status,score,homework_done,notes,created_by,created_at,updated_at\n" +
		"a-1,st-1,," + pm(1) + ",present,9,true,,,,\n" +
		"a-2,st-1,," + pm(2) + ",late,,false,опоздал на 10 минут,,,\n" +
		"a-3,st-2,," + pm(1) + ",absent,,,,,,\n" +
		"a-4,st-missing,," + pm(1) + ",present,,,,,,\n"
	reps := "id,student_id,period_start,period_end,attendance_summary,achievements,weaknesses,behavior,recommendations,overall_score,created_by,created_at,updated_at\n" +
		"r-1,st-1," + pm(1) + "," + pm(28) + ",Ходит,Тоны,,,Больше читать,8,u-alt,2026-07-20 10:00:00+00,\n"
	logs := "id,student_id,previous_teacher_user_id,new_teacher_user_id,previous_teacher_name,new_teacher_name,changed_by,changed_by_name,changed_by_email,reason,created_at\n" +
		"l-1,st-1,,u-alt,,Гульнар Тестова,u-boss,Директор,boss@example.com,Первое назначение,2026-07-01 10:00:00+00\n"
	files := map[string]string{"user_profiles.csv": profiles, "language_students.csv": students, "language_attendance.csv": att,
		"language_student_reports.csv": reps, "language_student_teacher_log.csv": logs, "other.csv": "foo,bar\n1,2\n"}
	send := func(commit bool) map[string]any {
		code, m := dir.importMany("/api/teaching/import", files, commit)
		if code != 200 {
			t.Fatalf("перенос: %d %v", code, m)
		}
		return m
	}
	p := send(false)
	if p["students"].(float64) != 2 || p["students_new"].(float64) != 1 || p["students_joined"].(float64) != 1 || p["marks_new"].(float64) != 3 ||
		p["marks_orphan"].(float64) != 1 || p["reports_new"].(float64) != 1 || p["log_new"].(float64) != 1 || p["done"].(bool) {
		t.Fatalf("предпросмотр: %v", p)
	}
	// учителя, которого нет в Qoldau, но у него есть ученик, который сейчас учится, перенос заведёт сам
	if fmt.Sprint(p["teachers_matched"]) != "[Гульнар Тестова]" || len(p["teachers_unmatched"].([]any)) != 0 || len(p["unknown"].([]any)) != 1 {
		t.Fatalf("учителя и файлы в предпросмотре: %v", p)
	}
	if cr := p["created"].([]any); len(cr) != 1 || cr[0].(map[string]any)["name"] != "Ушедший Учитель" || cr[0].(map[string]any)["password"] != "" {
		t.Fatalf("предпросмотр: новая учётка без пароля: %v", p["created"])
	}
	var n int
	db.QueryRow(`SELECT (SELECT COUNT(*) FROM lang_marks)+(SELECT COUNT(*) FROM users WHERE name='Ушедший Учитель')`).Scan(&n)
	if n != 0 {
		t.Fatal("предпросмотр не должен ничего записывать")
	}
	c := send(true)
	if !c["done"].(bool) {
		t.Fatalf("перенос не записан: %v", c)
	}
	// ученик из сделки и из Бугмашины — один и тот же, теперь у Гульнар, с данными Бугмашины
	db.QueryRow(`SELECT COUNT(*) FROM lang_students WHERE name='Олжас Серик'`).Scan(&n)
	if n != 1 {
		t.Fatalf("ученик раздвоился: %d", n)
	}
	ss := studentsOf(teachList(t1, "period=all"))
	o := ss["Олжас Серик"]
	if o == nil || o["level"] != "HSK2" || o["program"] != "4+1" || o["stats"].(map[string]any)["total"].(float64) != 2 {
		t.Fatalf("перенесённый ученик у учителя: %v", o)
	}
	all := studentsOf(teachList(dir, "period=all"))
	pk := all["Перизат Ким"]
	if pk["teacher"] != "Ушедший Учитель" || pk["ext_teacher"] != "" || pk["plan"].(float64) != 8 || pk["notes"] != "заметка, с запятой" {
		t.Fatalf("ученик учителя, которому перенос завёл учётку: %v", pk)
	}
	// новая учётка учителя: логин и пароль директор видит один раз, в ответе переноса; с ними учитель входит
	cr := c["created"].([]any)[0].(map[string]any)
	if cr["login"] == "" || len(cr["password"].(string)) < 8 {
		t.Fatalf("новая учётка учителя: %v", cr)
	}
	tn := newClient(t, dir.srv)
	tn.ok("POST", "/api/login", map[string]string{"login": cr["login"].(string), "password": cr["password"].(string)})
	if me := tn.ok("GET", "/api/state", nil); me["user"].(map[string]any)["role"] != "teacher" {
		t.Fatalf("новая учётка — не учитель: %v", me["user"])
	}
	card := t1.ok("GET", fmt.Sprintf("/api/teaching/students/%d", idOf(o)), nil)
	if len(card["reports"].([]any)) != 1 || len(card["log"].([]any)) != 1 {
		t.Fatalf("отчёт и журнал не перенеслись: %v", card)
	}
	// почта из Бугмашины никуда не записана
	for _, q := range []string{`SELECT COUNT(*) FROM lang_students WHERE (name||phone||notes||ext_teacher) LIKE '%@%'`, `SELECT COUNT(*) FROM lang_teacher_log WHERE (by_name||old_teacher||new_teacher) LIKE '%@%'`, `SELECT COUNT(*) FROM lang_reports WHERE author LIKE '%@%'`} {
		db.QueryRow(q).Scan(&n)
		if n != 0 {
			t.Fatal("в базу попал адрес почты: " + q)
		}
	}
	// повтор не создаёт дублей
	again := send(true)
	if again["students_new"].(float64) != 0 || again["marks_new"].(float64) != 0 || again["reports_new"].(float64) != 0 || again["log_new"].(float64) != 0 ||
		len(again["created"].([]any)) != 0 || fmt.Sprint(again["teachers_matched"]) != "[Гульнар Тестова Ушедший Учитель]" {
		t.Fatalf("повторный перенос создал дубли: %v", again)
	}
	// кредиты по перенесённым урокам идут текущему учителю ученика
	m, _ := teachPrevMonth()
	if teacherLessonCredits(t1id, m) != 2 {
		t.Fatalf("кредиты Гульнар за перенесённые уроки: %d", teacherLessonCredits(t1id, m))
	}
	// выгрузка для Excel — только директору
	code, _, _ := dir.do("GET", "/api/teaching/export?period=all", nil)
	if code != 200 {
		t.Fatalf("выгрузка: %d", code)
	}
	b, _ := json.Marshal(c)
	if strings.Contains(string(b), "@") {
		t.Fatal("в ответе переноса виден адрес почты")
	}
}

// importMany: несколько файлов одной загрузкой (как выбирает директор в окне переноса).
func (c *client) importMany(path string, files map[string]string, commit bool) (int, map[string]any) {
	c.t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if commit {
		w.WriteField("commit", "1")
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

// Журнал учителя: директор выбирает учителя и видит его учеников, отметки по дням и посещаемость;
// учитель видит только свой журнал, другие сотрудники — ничего.
func TestTeachingJournal(t *testing.T) {
	dir, emp, t1, t2, t1id, t2id := teachTeam(t)
	m, pm := teachPrevMonth()
	g := idOf(dir.ok("POST", "/api/teaching/groups", map[string]any{"name": "HSK1 вечер", "teacher_id": t1id, "schedule": "Пн/Ср/Пт 18:00"}))
	a := idOf(dir.ok("POST", "/api/teaching/students", map[string]any{"name": "Асель", "teacher_id": t1id, "group_id": g}))
	b := idOf(dir.ok("POST", "/api/teaching/students", map[string]any{"name": "Болат", "teacher_id": t1id}))
	c := idOf(dir.ok("POST", "/api/teaching/students", map[string]any{"name": "Чужой", "teacher_id": t2id}))
	t1.ok("POST", "/api/teaching/marks", map[string]any{"student_id": a, "day": pm(1), "status": "present", "score": 9})
	t1.ok("POST", "/api/teaching/marks", map[string]any{"student_id": a, "day": pm(3), "status": "absent"})
	t1.ok("POST", "/api/teaching/marks", map[string]any{"student_id": b, "day": pm(3), "status": "late"})
	t2.ok("POST", "/api/teaching/marks", map[string]any{"student_id": c, "day": pm(2), "status": "present"})

	j := dir.ok("GET", fmt.Sprintf("/api/teaching/journal?teacher=%d&month=%s", t1id, m), nil)
	if j["name"] != "Гульнар Тестова" || len(j["teachers"].([]any)) != 2 || len(j["groups"].([]any)) != 1 {
		t.Fatalf("журнал учителя: %v", j)
	}
	if d := j["days"].([]any); len(d) != 2 || d[0] != pm(1) || d[1] != pm(3) {
		t.Fatalf("дни уроков: %v", d)
	}
	st := map[string]map[string]any{}
	for _, x := range j["students"].([]any) {
		st[x.(map[string]any)["name"].(string)] = x.(map[string]any)
	}
	if len(st) != 2 || st["Асель"]["att"].(float64) != 50 || st["Асель"]["group"] != "HSK1 вечер" || st["Болат"]["att"].(float64) != 100 {
		t.Fatalf("ученики в журнале: %v", st)
	}
	mk := j["marks"].(map[string]any)[fmt.Sprint(a)].(map[string]any)[pm(1)].(map[string]any)
	if mk["status"] != "present" || mk["score"].(float64) != 9 {
		t.Fatalf("отметка: %v", mk)
	}
	// учитель видит только свой журнал, даже если просит чужой
	j2 := t2.ok("GET", fmt.Sprintf("/api/teaching/journal?teacher=%d&month=%s", t1id, m), nil)
	if l := j2["students"].([]any); len(l) != 1 || l[0].(map[string]any)["name"] != "Чужой" || len(j2["teachers"].([]any)) != 0 {
		t.Fatalf("учитель увидел чужой журнал: %v", j2)
	}
	emp["docs"].no("GET", "/api/teaching/journal?month="+m, nil)
}

// TestTeachWatch: «Контроль учителей» — сотрудник видит «Обучение» целиком (все учителя, ученики, группы,
// журнал любого учителя, таблицу контроля), но без ставки учителей и ничего не меняет.
func TestTeachWatch(t *testing.T) {
	setClock(t, "2026-12-16 11:00:00")
	dir, emp := setupTeam(t)
	ids := teamIDs(t, dir)
	tid := num(dir.ok("POST", "/api/users", map[string]any{"login": "uteach", "name": "Учитель Контроля", "role": "teacher", "password": "Teach-pass-2026"})["id"])
	teacher := newClient(t, dir.srv)
	teacher.ok("POST", "/api/login", map[string]string{"login": "uteach", "password": "Teach-pass-2026"})
	sid := idOf(teacher.ok("POST", "/api/teaching/students", map[string]any{"name": "Ученик Контроля", "phone": "+77000000099"}))
	watcher := emp["study"]
	if st, _, _ := watcher.do("GET", "/api/teaching", nil); st != 403 {
		t.Fatalf("без галочки «Обучение» открылось: %d", st)
	}
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", ids["study"]), map[string]any{"teach_watch": true})
	d := watcher.ok("GET", "/api/teaching?period=all", nil)
	if d["is_dir"] != true || d["watch"] != true || len(d["students"].([]any)) != 1 || d["control"] == nil {
		t.Fatalf("«Контроль учителей» не видит всех: %v", d)
	}
	if _, ok := d["rate"]; ok {
		t.Error("«Контроль учителей» видит ставку учителей")
	}
	if st, _, _ := watcher.do("GET", fmt.Sprintf("/api/teaching/students/%d", sid), nil); st != 200 {
		t.Errorf("карточка ученика: %d", st)
	}
	if j := watcher.ok("GET", fmt.Sprintf("/api/teaching/journal?teacher=%d", tid), nil); num(j["teacher"]) != tid {
		t.Errorf("журнал учителя: %v", j["teacher"])
	}
	// ничего не меняет
	for _, c := range []struct{ m, p string }{
		{"POST", "/api/teaching/marks"}, {"POST", "/api/teaching/students"}, {"PATCH", fmt.Sprintf("/api/teaching/students/%d", sid)},
		{"POST", "/api/teaching/assign"}, {"GET", "/api/teaching/credits"}, {"POST", "/api/teaching/rate"},
	} {
		if st, _, _ := watcher.do(c.m, c.p, map[string]any{"student_id": sid, "day": "2026-12-16", "status": "present", "name": "Взлом", "rate": 1}); st < 400 {
			t.Errorf("«Контроль учителей» смог %s %s: %d", c.m, c.p, st)
		}
	}
	// галочку сняли — раздел закрылся
	dir.ok("PATCH", fmt.Sprintf("/api/users/%d", ids["study"]), map[string]any{"teach_watch": false})
	if st, _, _ := watcher.do("GET", "/api/teaching", nil); st != 403 {
		t.Errorf("галочку сняли, а «Обучение» открыто: %d", st)
	}
}
