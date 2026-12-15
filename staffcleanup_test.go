package main

import (
	"fmt"
	"testing"
)

// «Продажник» в окне сделки, «Удалить» убирает карточку в архив, «Его больше нет» в «Учётках из Бугмашины».
func TestDealSellerAndStaffCleanup(t *testing.T) {
	setClock(t, "2026-12-15 10:00:00")
	dir, _ := setupTeam(t)
	asel := addSeller(t, dir, "asel", "Асель Тестова")
	addSeller(t, dir, "bota2", "Ботагоз Пробная")
	dir.ok("GET", "/api/salespay/staff", nil) // карточки продажников
	card := func(login string) int64 {
		var id int64
		db.QueryRow(`SELECT s.id FROM sp_staff s JOIN users u ON u.id=s.user_id WHERE u.login=?`, login).Scan(&id)
		return id
	}
	aselCard, botaCard := card("asel"), card("bota2")
	if aselCard == 0 || botaCard == 0 {
		t.Fatal("нет карточек продажников")
	}

	// сделка №592: в Бугмашине менеджер записан иначе — продажник не найден, бонус никому
	did := num(dir.ok("POST", "/api/deals", map[string]any{"client": "Клиент Пятьсот", "contract_no": "592", "amount": 900_000, "date": "2026-12-05", "manager": "Асел Т."})["id"])
	d := dir.ok("GET", fmt.Sprintf("/api/deals/%d", did), nil)
	if num(d["seller_id"]) != 0 || len(d["sellers"].([]any)) < 2 {
		t.Fatalf("до выбора: %v %v", d["seller_id"], d["sellers"])
	}
	mine := func() int { return len(asel.ok("GET", "/api/my/sales?month=2026-12", nil)["deals"].([]any)) }
	if n := mine(); n != 0 {
		t.Fatalf("сделка уже у Асель: %d", n)
	}
	// директор выбирает продажника в окне сделки
	dir.ok("PATCH", fmt.Sprintf("/api/deals/%d", did), map[string]any{"staff_id": aselCard})
	d = dir.ok("GET", fmt.Sprintf("/api/deals/%d", did), nil)
	if num(d["seller_id"]) != aselCard || d["manager"] != "Асель Тестова" {
		t.Fatalf("после выбора: %v %v", d["seller_id"], d["manager"])
	}
	if n := mine(); n != 1 {
		t.Fatalf("сделка не появилась в «Моих продажах»: %d", n)
	}
	dir.no("PATCH", fmt.Sprintf("/api/deals/%d", did), map[string]any{"staff_id": 999999})

	// «Удалить» в «Сотрудниках»: карточка уходит в архив и пропадает из выбора продажника
	var botaID int64
	db.QueryRow(`SELECT id FROM users WHERE login='bota2'`).Scan(&botaID)
	dir.ok("DELETE", fmt.Sprintf("/api/users/%d", botaID), nil)
	var arch string
	db.QueryRow(`SELECT archived_from FROM sp_staff WHERE id=?`, botaCard).Scan(&arch)
	if arch != "2026-12" {
		t.Fatalf("карточка удалённого не в архиве: %q", arch)
	}
	for _, x := range dir.ok("GET", fmt.Sprintf("/api/deals/%d", did), nil)["sellers"].([]any) {
		if num(x.(map[string]any)["id"]) == botaCard {
			t.Fatal("удалённый сотрудник остался в выборе продажника")
		}
	}
	// удалённый раньше этой версии — уберётся фоновой проверкой
	db.Exec(`UPDATE sp_staff SET archived_from='' WHERE id=?`, botaCard)
	if n := archiveDeletedStaff(); n != 1 {
		t.Fatalf("фоновая уборка: %d", n)
	}

	// «Учётки из Бугмашины»: карточка без учётки — «Его больше нет — в архив»
	res, _ := db.Exec(`INSERT INTO sp_staff(ext_id,name,kind,rule,created_at,updated_at) VALUES('bm-old','Старый Сотрудник','manager','{}',?,?)`, nowS(), nowS())
	old, _ := res.LastInsertId()
	r := dir.ok("POST", "/api/users/bm", map[string]any{"items": []map[string]any{{"staff_id": old, "action": "archive"}}})
	if l := r["archived"].([]any); len(l) != 1 || l[0] != "Старый Сотрудник" {
		t.Fatalf("в архив: %v", r)
	}
	db.QueryRow(`SELECT archived_from FROM sp_staff WHERE id=?`, old).Scan(&arch)
	if arch != "2026-12" {
		t.Fatalf("карточка из Бугмашины не в архиве: %q", arch)
	}
	for _, x := range dir.ok("GET", "/api/users/bm", nil)["cards"].([]any) {
		if num(x.(map[string]any)["staff_id"]) == old {
			t.Fatal("архивная карточка осталась в «Учётках из Бугмашины»")
		}
	}
}

// Месяц уже с «снимком» сотрудников (перенос из Бугмашины или закрытие), а продажника выбирают из тех,
// кого в снимке нет: выбор должен остаться, а продажник — появиться в журнале с бонусом.
func TestDealSellerNotInMonthSnapshot(t *testing.T) {
	setClock(t, "2026-12-15 10:00:00")
	dir, _ := setupTeam(t)
	addSeller(t, dir, "asel", "Асель Тестова")
	addSeller(t, dir, "nova", "Новая Продажница")
	dir.ok("GET", "/api/salespay/staff", nil) // карточки продажников
	card := func(login string) int64 {
		var id int64
		db.QueryRow(`SELECT s.id FROM sp_staff s JOIN users u ON u.id=s.user_id WHERE u.login=?`, login).Scan(&id)
		return id
	}
	aselCard, novaCard := card("asel"), card("nova")
	// снимок декабря — только с Асель (как после переноса из Бугмашины)
	var aselJSON string
	db.QueryRow(`SELECT json_array(json_object('id',id,'name',name,'kind',kind)) FROM sp_staff WHERE id=?`, aselCard).Scan(&aselJSON)
	if _, err := db.Exec(`INSERT INTO sp_snap(month,staff,depts,source,created_at) VALUES('2026-12',?,'[]','bugmashina',?)`, aselJSON, nowS()); err != nil {
		t.Fatal(err)
	}
	did := num(dir.ok("POST", "/api/deals", map[string]any{"client": "Клиент Снимок", "contract_no": "777", "amount": 1_500_000, "date": "2026-12-08", "program": "Бакалавриат"})["id"])
	row := func() map[string]any {
		_, _, list := dir.do("GET", "/api/salespay/journal?month=2026-12", nil)
		for _, x := range list {
			if m := x.(map[string]any); num(m["deal_id"]) == did {
				return m
			}
		}
		t.Fatal("сделки нет в журнале")
		return nil
	}
	if r := row(); r["seller"] != "" {
		t.Fatalf("до выбора продажник уже есть: %v", r)
	}
	dir.ok("POST", "/api/salespay/deal-seller", map[string]any{"deal_id": did, "staff_id": novaCard})
	if r := row(); r["seller"] != "Новая Продажница" {
		t.Fatalf("выбранный продажник не держится, если его нет в снимке месяца: %v", r)
	}
}
