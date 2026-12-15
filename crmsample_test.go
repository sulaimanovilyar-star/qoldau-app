package main

import "testing"

// Пример данных CRM удаляется один раз; настоящие записи, похожие на пример, остаются.
func TestCRMRemoveSamples(t *testing.T) {
	setupServer(t)
	alive := func(col, id string) bool {
		var n int
		db.QueryRow(`SELECT COUNT(*) FROM crm_docs WHERE col=? AND id=? AND deleted=0`, col, id).Scan(&n)
		return n == 1
	}
	// пример
	crmSysPut("companies", "c1", map[string]any{"name": "ИП «Береке Маркет»", "bin": "900101300123"})
	crmSysPut("clients", "k1", map[string]any{"name": "Ерлан Касымов", "phone": "+7 705 555-78-90", "companyId": "c1"})
	crmSysPut("products", "p1", map[string]any{"name": "Кассовый терминал", "sku": "POS-10"})
	crmSysPut("deals", "d1", map[string]any{"title": "Кассовые терминалы", "client": "k1", "amount": 420000})
	crmSysPut("tasks", "t1", map[string]any{"text": "Демонстрация терминала", "deal": "d1", "client": "k1"})
	crmSysPut("notes", "n1", map[string]any{"ref": "deals/d1", "type": "event", "text": "Сделка создана"})
	// настоящее, хотя похоже
	crmSysPut("clients", "k2", map[string]any{"name": "Мария Ким", "phone": "+7 707 123 45 67"})              // другой телефон
	crmSysPut("deals", "d2", map[string]any{"title": "Кассовые терминалы", "client": "k2", "amount": 1})      // настоящий клиент
	crmSysPut("companies", "c2", map[string]any{"name": "ТОО «Дала Логистик» (наша)", "bin": "180540012345"}) // переименовали
	crmSysPut("notes", "n2", map[string]any{"ref": "deals/d2", "type": "msg", "text": "Настоящая история"})
	crmSysPut("tasks", "t2", map[string]any{"text": "Позвонить", "deal": "d2"})
	before := crmCurSeq()

	if n := crmRemoveSamples(); n != 6 {
		t.Fatalf("удалено %d записей, ждали 6", n)
	}
	for _, x := range [][2]string{{"companies", "c1"}, {"clients", "k1"}, {"products", "p1"}, {"deals", "d1"}, {"tasks", "t1"}, {"notes", "n1"}} {
		if alive(x[0], x[1]) {
			t.Errorf("запись примера осталась: %v", x)
		}
	}
	for _, x := range [][2]string{{"clients", "k2"}, {"deals", "d2"}, {"companies", "c2"}, {"notes", "n2"}, {"tasks", "t2"}} {
		if !alive(x[0], x[1]) {
			t.Errorf("удалена настоящая запись: %v", x)
		}
	}
	if crmCurSeq() <= before {
		t.Fatal("окна CRM не узнают об удалении: номер изменений не вырос")
	}
	// второй раз ничего не делает (и пример, загруженный потом, уже не трогает)
	crmSysPut("products", "p3", map[string]any{"name": "Монтаж оборудования", "sku": "SRV-01"})
	if n := crmRemoveSamples(); n != 0 || !alive("products", "p3") {
		t.Fatalf("повторная чистка: %d", n)
	}
}
