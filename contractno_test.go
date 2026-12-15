package main

import (
	"fmt"
	"strings"
	"testing"
)

func TestContractNumbers(t *testing.T) {
	setClock(t, "2026-12-14 11:00:00")
	dir, emp := setupTeam(t)
	next := func() string { return dir.ok("GET", "/api/deals/next-no", nil)["next"].(string) }
	if n := next(); n != "1" {
		t.Fatalf("первый номер: %s", n)
	}
	deal := func(no, date string) int64 {
		return num(dir.ok("POST", "/api/deals", map[string]any{"client": "Клиент " + no, "date": date, "contract_no": no, "amount": 100})["id"])
	}
	deal("1818", "2026-03-07") // старая опечатка
	for i := 0; i < 31; i++ {
		deal(fmt.Sprint(500+i), fmt.Sprintf("2026-11-%02d", 1+i%28))
	}
	deal("№531", "2026-12-01")
	if n := next(); n != "532" {
		t.Fatalf("следующий номер: %s (опечатка 1818 не должна сбивать счёт)", n)
	}
	// номер подставлен и не менялся: если его уже заняли, берётся следующий свободный
	r := dir.ok("POST", "/api/deals", map[string]any{"client": "Первый", "contract_no": "532", "contract_auto": true, "amount": 1})
	r2 := dir.ok("POST", "/api/deals", map[string]any{"client": "Второй", "contract_no": "532", "contract_auto": true, "amount": 1})
	no := func(id any) string {
		return dir.ok("GET", fmt.Sprintf("/api/deals/%d", num(id)), nil)["contract_no"].(string)
	}
	if a, b := no(r["id"]), no(r2["id"]); a != "532" || b != "533" {
		t.Fatalf("одновременные сделки: %s и %s", a, b)
	}
	// пустой номер с подстановкой — тоже следующий
	r3 := dir.ok("POST", "/api/deals", map[string]any{"client": "Третий", "contract_no": "", "contract_auto": true, "amount": 1})
	if n := no(r3["id"]); n != "534" {
		t.Fatalf("пустой номер с подстановкой: %s", n)
	}
	// номер руками: занятый не сохраняется (и с «№», и без)
	// директору ошибка называет сделку с этим номером, чтобы её можно было найти
	if m := dir.no("POST", "/api/deals", map[string]any{"client": "Повтор", "contract_no": "531", "amount": 1}); !strings.Contains(m, "«Клиент №531» от 01.12.2026") {
		t.Fatalf("ошибка не называет сделку: %s", m)
	}
	// поиск в «Продажах» по номеру находит сделку из другого месяца
	found := dir.ok("GET", "/api/deals?mode=main&month=2026-12&q=505", nil)["deals"].([]any)
	if len(found) != 1 || found[0].(map[string]any)["contract_no"] != "505" {
		t.Fatalf("поиск по номеру из ноября: %v", found)
	}
	dir.no("POST", "/api/deals", map[string]any{"client": "Повтор", "contract_no": "№ 520", "amount": 1})
	dir.ok("POST", "/api/deals", map[string]any{"client": "Свой номер", "contract_no": "777", "amount": 1})
	dir.ok("POST", "/api/deals", map[string]any{"client": "Без номера", "amount": 1})
	// правка: свой же номер можно оставить, чужой — нельзя
	dir.ok("PATCH", fmt.Sprintf("/api/deals/%d", num(r["id"])), map[string]any{"contract_no": "532", "note": "x"})
	dir.no("PATCH", fmt.Sprintf("/api/deals/%d", num(r["id"])), map[string]any{"contract_no": "533"})
	// кто видит следующий номер: продажи и директор — да, остальные — нет
	emp["docs"].no("GET", "/api/deals/next-no", nil)
}
