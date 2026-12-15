package main

// Пример данных CRM (кнопка «Загрузить пример» в web/crm/crm.js, функция sample()) в общей базе Qoldau
// не нужен: менеджеры путают его с настоящими сделками. Кнопку в программе убрали, а уже загруженный
// пример сервер удаляет один раз при запуске (настройка crm_samples_removed).
//
// Записи примера узнаются по придуманным значениям, которых у настоящих клиентов не бывает:
// БИН компаний, телефоны с 555, артикулы товаров — вместе с названием. Сделки примера — по названию
// и контакту из примера, их задачи и история — по сделке. Запись, которую уже переименовали
// или привязали к настоящему контакту, остаётся.

import (
	"encoding/json"
	"log"
	"strings"
)

// коллекция → поле, которое вместе с именем отличает запись примера
var crmSampleKey = map[string]string{"companies": "bin", "clients": "phone", "products": "sku"}

var crmSampleSig = map[string][][2]string{
	"companies": {{"ТОО «Дала Логистик»", "180540012345"}, {"ИП «Береке Маркет»", "900101300123"}},
	"clients": {{"Айбек Нурланов", "+7 701 555-12-34"}, {"Сауле Ахметова", "+7 702 555-45-67"},
		{"Ерлан Касымов", "+7 705 555-78-90"}, {"Мария Ким", "+7 707 555-11-22"}},
	"products": {{"Стеллаж складской 2 м", "ST-200"}, {"Монтаж оборудования", "SRV-01"}, {"Кассовый терминал", "POS-10"}},
}

var crmSampleDeals = map[string]bool{
	"Поставка стеллажей": true, "Годовое обслуживание": true, "Оборудование для склада": true,
	"Кассовые терминалы": true, "Рекламная кампания": true, "Доставка по городу": true,
}

// crmRemoveSamples удаляет пример данных CRM (один раз). Возвращает, сколько записей удалено.
func crmRemoveSamples() int {
	if setting("crm_samples_removed") != "" {
		return 0
	}
	rows, err := db.Query(`SELECT col,id,data FROM crm_docs WHERE deleted=0 AND col IN ('companies','clients','products','deals','tasks','notes')`)
	if err != nil {
		return 0
	}
	type doc struct {
		col, id string
		m       map[string]any
	}
	var docs []doc
	for rows.Next() {
		var c, id, d string
		if rows.Scan(&c, &id, &d) != nil {
			continue
		}
		var m map[string]any
		if json.Unmarshal([]byte(d), &m) == nil {
			docs = append(docs, doc{c, id, m})
		}
	}
	rows.Close()

	kill := map[string]bool{} // "коллекция/id", как ссылки в истории (notes.ref)
	clients := map[string]bool{}
	for _, d := range docs {
		key, ok := crmSampleKey[d.col]
		if !ok {
			continue
		}
		for _, s := range crmSampleSig[d.col] {
			if str(d.m["name"]) == s[0] && str(d.m[key]) == s[1] {
				kill[d.col+"/"+d.id] = true
				if d.col == "clients" {
					clients[d.id] = true
				}
			}
		}
	}
	deals := map[string]bool{}
	for _, d := range docs {
		if d.col == "deals" && crmSampleDeals[str(d.m["title"])] && clients[str(d.m["client"])] {
			kill["deals/"+d.id] = true
			deals[d.id] = true
		}
	}
	for _, d := range docs {
		switch {
		case d.col == "tasks" && deals[str(d.m["deal"])]:
			kill["tasks/"+d.id] = true
		case d.col == "notes" && kill[str(d.m["ref"])]:
			kill["notes/"+d.id] = true
		}
	}
	if len(kill) > 0 {
		crmMu.Lock()
		for k := range kill {
			col, id, _ := strings.Cut(k, "/")
			seq := crmCurSeq() + 1 // окна CRM узнают об удалении, как о любом изменении
			if _, err := db.Exec(`UPDATE crm_docs SET data='',deleted=1,seq=?,updated_at=?,updated_by=0 WHERE col=? AND id=? AND deleted=0`, seq, nowS(), col, id); err == nil {
				crmSeq = seq
			}
		}
		crmMu.Unlock()
		log.Printf("CRM: удалён пример данных, записей: %d", len(kill))
	}
	setSetting("crm_samples_removed", nowS())
	return len(kill)
}
