package main

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestNumWordsRu(t *testing.T) {
	for n, want := range map[int64]string{
		0:             "ноль",
		1:             "один",
		11:            "одиннадцать",
		21:            "двадцать один",
		111:           "сто одиннадцать",
		1000:          "одна тысяча",
		2000:          "две тысячи",
		5000:          "пять тысяч",
		11000:         "одиннадцать тысяч",
		21000:         "двадцать одна тысяча",
		100000:        "сто тысяч",
		1250000:       "один миллион двести пятьдесят тысяч",
		2000001:       "два миллиона один",
		3_400_000_000: "три миллиарда четыреста миллионов",
	} {
		eq(t, fmt.Sprint(n), numWordsRu(n, false), want)
	}
	eq(t, "с тенге", numWordsRu(1250000, true), "Один миллион двести пятьдесят тысяч тенге")
}

func TestSplitPayments3(t *testing.T) {
	for amount, want := range map[int64][3]int64{
		700000:  {300000, 200000, 200000},
		1000000: {430000, 290000, 280000}, // 285 000 округляется вверх, как Math.round в Бугмашине
		0:       {0, 0, 0},
	} {
		got := splitPayments3(amount)
		eq(t, fmt.Sprint(amount), got, want)
		if amount > 0 && got[0]+got[1]+got[2] != amount {
			t.Fatalf("%d: платежи не сходятся с суммой: %v", amount, got)
		}
	}
}

func fullFields() ContractFields {
	return ContractFields{ContractNo: "Q-17", Date: "2026-12-11", ClientFio: "Тестова Айгерим Болатовна", ClientIin: "990101400123", ClientPhone: "+7 701 000 00 00",
		Amount: 1250000, CandidateFio: "Тестов Нурлан", CandidateIin: "080202500456", B1: 500000, B2: 400000, B3: 350000,
		B1Date: "2026-12-11", B2Date: "2027-02-01", B3Date: "2027-05-01", ReceiptNo: "K-5", RefContractNo: "Q-17", PreviouslyPaid: 250000, Purpose: "Оплата по договору", PaymentForm: "cash"}
}

// readDocx: проверяет, что файл Word — правильный zip с правильными XML, и возвращает текст документа.
func readDocx(t *testing.T, data []byte) string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("не zip: %v", err)
	}
	var text strings.Builder
	need := map[string]bool{"[Content_Types].xml": true, "_rels/.rels": true, "word/document.xml": true, "word/styles.xml": true, "word/header1.xml": true, "word/footer1.xml": true, "word/media/logo.jpg": true}
	for _, f := range z.File {
		delete(need, f.Name)
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		if !strings.HasSuffix(f.Name, ".xml") && !strings.HasSuffix(f.Name, ".rels") {
			continue
		}
		dec := xml.NewDecoder(bytes.NewReader(b))
		inText := false
		for {
			tok, err := dec.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("%s: испорченный XML: %v", f.Name, err)
			}
			if f.Name != "word/document.xml" {
				continue
			}
			switch v := tok.(type) {
			case xml.StartElement:
				inText = v.Name.Local == "t"
			case xml.EndElement:
				if v.Name.Local == "p" {
					text.WriteString("\n")
				}
				inText = false
			case xml.CharData:
				if inText {
					text.Write(v)
				}
			}
		}
	}
	if len(need) > 0 {
		t.Fatalf("в файле нет частей: %v", keysOf(need))
	}
	return text.String()
}

func TestContractTemplatesRender(t *testing.T) {
	if len(contractDB.Templates) != 8 {
		t.Fatalf("шаблонов %d, а должно быть 8", len(contractDB.Templates))
	}
	for _, tp := range contractDB.Templates {
		if tp.ID == "kz14" || tp.ID == "turkey14" {
			t.Fatalf("шаблона %s быть не должно: такой программы нет", tp.ID)
		}
		for _, lang := range []string{"ru", "kk"} {
			if lang == "kk" && tp.ID == "bachelor" {
				continue
			}
			d := &cDoc{t: contractTemplate(tp.ID), f: fullFields(), lang: lang, req: testReq()}
			if miss := d.f.validate(d.t); len(miss) > 0 {
				t.Fatalf("%s: полные поля не прошли проверку: %v", tp.ID, miss)
			}
			data, err := d.docx()
			if err != nil {
				t.Fatal(err)
			}
			text := readDocx(t, data)
			if strings.Contains(text, "{{") {
				t.Fatalf("%s/%s: осталась незаполненная метка", tp.ID, lang)
			}
			if strings.Contains(text, "₸") {
				t.Fatalf("%s/%s: знак ₸ рядом со словом «тенге»", tp.ID, lang)
			}
			if !strings.Contains(text, "Выдуманов") || !strings.Contains(text, "KZ00TEST") || strings.Contains(text, "____________\u00a0") {
				t.Fatalf("%s/%s: нет реквизитов ИП", tp.ID, lang)
			}
			if !strings.Contains(text, "Тестова Айгерим Болатовна") {
				t.Fatalf("%s/%s: нет ФИО клиента", tp.ID, lang)
			}
			if tp.Kind == "receipt" {
				if !strings.Contains(text, "1 250 000") || !strings.Contains(text, "1 500 000") {
					t.Fatalf("%s/%s: в квитанции нет суммы или итога:\n%s", tp.ID, lang, text)
				}
				continue
			}
			if !strings.Contains(text, "990101400123") || !strings.Contains(text, "Q-17") {
				t.Fatalf("%s/%s: нет ИИН или номера договора", tp.ID, lang)
			}
			if lang == "ru" && strings.Contains(text, "тенге) тенге") {
				t.Fatalf("%s: «тенге» повторяется в цене", tp.ID)
			}
			if strings.Contains(d.html(), "{{") {
				t.Fatalf("%s/%s: в предпросмотре осталась метка", tp.ID, lang)
			}
		}
	}
	// на казахском абзацы договоров должны быть переведены (заголовки, разделы, текст)
	total, miss := 0, []string{}
	for _, tp := range contractDB.Templates {
		if tp.ID == "bachelor" {
			continue // только на русском
		}
		for _, b := range tp.Blocks {
			var ss []string
			switch b.K {
			case "title", "section":
				ss = []string{b.Text}
			case "p":
				for _, r := range b.Runs {
					ss = append(ss, r.T)
				}
			}
			for _, s := range ss {
				if strings.TrimSpace(s) == "" {
					continue
				}
				total++
				if _, ok := contractDB.KK[strings.TrimSpace(s)]; !ok {
					miss = append(miss, tp.ID+": "+trunc(s, 60))
				}
			}
		}
	}
	t.Logf("казахский перевод: %d из %d строк", total-len(miss), total)
	for _, m := range miss {
		t.Log(m)
	}
	if len(miss)*20 > total {
		t.Fatalf("без перевода больше 5%% строк: %d, например %v", len(miss), miss[:3])
	}
}

func TestContractValidate(t *testing.T) {
	bach := contractTemplate("bachelor")
	f := fullFields()
	f.clean()
	if m := f.validate(bach); len(m) > 0 {
		t.Fatal(m)
	}
	bad := f
	bad.ClientIin, bad.B3 = "12345", 1
	m := strings.Join(bad.validate(bach), "; ")
	for _, want := range []string{"ИИН клиента", "Сумма трёх платежей"} {
		if !strings.Contains(m, want) {
			t.Fatalf("нет ошибки %q: %s", want, m)
		}
	}
	bad = f
	bad.B2Date = "2026-01-01"
	if m := strings.Join(bad.validate(bach), "; "); !strings.Contains(m, "по порядку") {
		t.Fatalf("даты не по порядку должны отклоняться: %s", m)
	}
	bad = f
	bad.CandidateFio, bad.CandidateIin = "", ""
	if m := strings.Join(bad.validate(bach), "; "); !strings.Contains(m, "ФИО кандидата") || !strings.Contains(m, "ИИН кандидата") {
		t.Fatalf("кандидат обязателен в бакалавриате: %s", m)
	}
	// в языковом договоре кандидат не нужен, но вписанный неправильный ИИН ловится
	lang := contractTemplate("lang1")
	bad = f
	bad.CandidateFio, bad.CandidateIin = "", ""
	if m := bad.validate(lang); len(m) > 0 {
		t.Fatalf("языковой договор без кандидата: %v", m)
	}
	bad.CandidateIin = "123"
	if m := strings.Join(bad.validate(lang), "; "); !strings.Contains(m, "ИИН кандидата") {
		t.Fatalf("неверный ИИН кандидата должен ловиться: %s", m)
	}
	// квитанции ИИН не нужен, а банк рассрочки нужен
	rec := contractTemplate("receipt")
	bad = f
	bad.ClientIin, bad.PaymentForm, bad.Bank = "", "installment", ""
	if m := strings.Join(bad.validate(rec), "; "); m != "Банк рассрочки" {
		t.Fatalf("квитанция: %s", m)
	}
	// пробелы в ИИН убираются, управляющие символы вычищаются
	g := ContractFields{ClientIin: "990 101 400 123", ClientFio: "  Имя\x01  Фамилия ", PaymentForm: "x"}
	g.clean()
	eq(t, "иин", g.ClientIin, "990101400123")
	eq(t, "фио", g.ClientFio, "Имя Фамилия")
	eq(t, "форма", g.PaymentForm, "both")
}

// docx: сохранить договор и скачать его файл, как это делает страница.
// Номер сохранённого договора возвращается в заголовке X-Contract-Id ответа.
func (c *client) docx(body any) (int, []byte, http.Header) {
	c.t.Helper()
	code, m, _ := c.do("POST", "/api/contracts", body)
	if code != 200 {
		e, _ := m["error"].(string)
		return code, []byte(e), nil
	}
	fcode, raw, h := c.get(m["url"].(string), nil)
	h.Set("X-Contract-Id", fmt.Sprint(num(m["id"])))
	return fcode, raw, h
}

func TestContractsAPI(t *testing.T) {
	dir, emp := setupTeam(t)
	tp := dir.ok("GET", "/api/contracts/templates", nil)
	if len(tp["templates"].([]any)) != 8 || len(tp["req_missing"].([]any)) != 7 {
		t.Fatalf("шаблоны и реквизиты: %v", tp["req_missing"])
	}
	// без реквизитов ИП договор не выпускается
	if e := dir.no("POST", "/api/contracts", map[string]any{"template": "lang1", "fields": fullFields()}); !strings.Contains(e, "реквизиты ИП") {
		t.Fatalf("без реквизитов: %q", e)
	}
	setTestReq(dir)
	if tp := dir.ok("GET", "/api/contracts/templates", nil); len(tp["req_missing"].([]any)) != 0 || len(tp["req_missing_kk"].([]any)) != 0 {
		t.Fatalf("реквизиты не сохранились: %v", tp)
	}
	// сотрудники отдела исполнения договоры не выпускают и не видят
	emp["docs"].no("GET", "/api/contracts", nil)
	emp["docs"].no("GET", "/api/contracts/templates", nil)
	if code, _, _ := emp["visa"].docx(map[string]any{"template": "lang1", "fields": fullFields()}); code == 200 {
		t.Fatal("сотрудник выпустил договор")
	}

	deal := num(dir.ok("POST", "/api/deals", map[string]any{"client": "Тестова Айгерим Болатовна", "phone": "+77010000000", "amount": 1_400_000, "date": "2026-12-01",
		"program": "Программа 4 + 6", "contract_no": "Q-17", "first_payment": 600_000, "payment_method": "cash"})["id"])
	pre := dir.ok("GET", fmt.Sprintf("/api/contracts/prefill?deal=%d", deal), nil)
	eq(t, "шаблон по программе", pre["template"], any("plus46"))
	c := pre["contract"].(map[string]any)
	eq(t, "клиент", c["client_fio"], any("Тестова Айгерим Болатовна"))
	eq(t, "сумма", num(c["amount"]), 1_400_000)
	eq(t, "номер", c["contract_no"], any("Q-17"))
	r := pre["receipt"].(map[string]any)
	eq(t, "оплата в квитанции", num(r["amount"]), 600_000)
	eq(t, "форма оплаты", r["payment_form"], any("cash"))
	eq(t, "дата оплаты", r["date"], any("2026-12-01"))
	dir.no("GET", "/api/contracts/prefill?deal=999", nil)

	// предпросмотр показывает, чего не хватает
	pv := dir.ok("POST", "/api/contracts/preview", map[string]any{"template": "plus46", "fields": c})
	if !strings.Contains(fmt.Sprint(pv["missing"]), "ИИН клиента") || !strings.Contains(pv["html"].(string), "Тестова Айгерим") {
		t.Fatalf("предпросмотр: %v", pv["missing"])
	}
	if code, raw, _ := dir.docx(map[string]any{"template": "plus46", "deal_id": deal, "fields": c}); code != 400 || !strings.Contains(string(raw), "ИИН клиента") {
		t.Fatalf("без ИИН договор не должен выпускаться: %d %s", code, raw)
	}
	dir.no("POST", "/api/contracts/preview", map[string]any{"template": "kz14", "fields": c})

	c["client_iin"] = "990101400123"
	code, raw, h := dir.docx(map[string]any{"template": "plus46", "lang": "kk", "deal_id": deal, "fields": c})
	if code != 200 {
		t.Fatalf("договор: %d %s", code, raw)
	}
	if !strings.Contains(h.Get("Content-Type"), "wordprocessingml") || !strings.Contains(h.Get("Content-Disposition"), ".docx") {
		t.Fatalf("заголовки файла: %v", h)
	}
	if text := readDocx(t, raw); !strings.Contains(text, "ШАРТ") {
		t.Fatal("казахский договор без слова «ШАРТ»")
	}
	id := h.Get("X-Contract-Id")
	list := dir.list(fmt.Sprintf("/api/contracts?deal=%d", deal))
	if len(list) != 1 || fmt.Sprint(num(list[0].(map[string]any)["id"])) != id {
		t.Fatalf("договор не запомнился: %v", list)
	}
	saved := list[0].(map[string]any)
	eq(t, "язык", saved["lang"], any("kk"))
	eq(t, "кто выпустил", saved["by"], any("Директор"))
	if saved["fields"].(map[string]any)["client_iin"] != "990101400123" {
		t.Fatal("поля договора не сохранились")
	}

	// перевыпуск с исправлением — та же запись, не новая
	c["amount"] = 1_500_000
	if code, _, h2 := dir.docx(map[string]any{"id": num(saved["id"]), "template": "plus46", "deal_id": deal, "fields": c}); code != 200 || h2.Get("X-Contract-Id") != id {
		t.Fatalf("перевыпуск: %d %s", code, h2.Get("X-Contract-Id"))
	}
	list = dir.list("/api/contracts?q=Айгерим")
	if len(list) != 1 || num(list[0].(map[string]any)["amount"]) != 1_500_000 {
		t.Fatalf("перевыпуск должен обновить запись: %v", list)
	}

	// квитанция по оплате из сделки
	r["receipt_no"] = "K-1"
	if code, raw, _ := dir.docx(map[string]any{"template": "receipt", "deal_id": deal, "fields": r}); code != 200 {
		t.Fatalf("квитанция: %d %s", code, raw)
	}
	if len(dir.list(fmt.Sprintf("/api/contracts?deal=%d", deal))) != 2 {
		t.Fatal("квитанция не запомнилась")
	}

	// удаление сделки не удаляет договор, а отвязывает
	dir.ok("DELETE", fmt.Sprintf("/api/deals/%d", deal), nil)
	all := dir.list("/api/contracts")
	if len(all) != 2 || all[0].(map[string]any)["deal_id"] != nil {
		t.Fatalf("после удаления сделки договоры должны остаться без сделки: %v", all)
	}
	dir.ok("DELETE", "/api/contracts/"+id, nil)
	dir.no("DELETE", "/api/contracts/"+id, nil)
	if len(dir.list("/api/contracts")) != 1 {
		t.Fatal("договор не удалился")
	}
}

func TestContractFileAccess(t *testing.T) {
	dir, emp := setupTeam(t)
	setTestReq(dir)
	m := dir.ok("POST", "/api/contracts", map[string]any{"template": "lang1", "fields": fullFields()})
	url := m["url"].(string)
	if code, _, _ := emp["docs"].get(url, nil); code == 200 {
		t.Fatal("сотрудник скачал договор")
	}
	if code, raw, _ := dir.get(url, nil); code != 200 || !strings.Contains(readDocx(t, raw), "Тестова Айгерим") {
		t.Fatalf("директор не скачал договор: %d", code)
	}
	if code, _, _ := dir.get("/api/contracts/999/docx", nil); code != 404 {
		t.Fatalf("чужой номер: %d", code)
	}
}

func TestContractsAudit(t *testing.T) {
	dir, _ := setupTeam(t)
	setTestReq(dir)
	m := dir.ok("POST", "/api/contracts", map[string]any{"template": "lang1", "fields": fullFields()})
	dir.get(m["url"].(string), nil)
	seen := map[string]string{}
	for _, x := range dir.ok("GET", "/api/audit", nil)["rows"].([]any) {
		r := x.(map[string]any)
		seen[r["action"].(string)], _ = r["detail"].(string)
	}
	eq(t, "сохранение в журнале", seen["Сохранил договор"], "Тестова Айгерим Болатовна · №Q-17")
	eq(t, "скачивание в журнале", seen["Скачал договор"], "Тестова Айгерим Болатовна · №Q-17")
}

// testReq: выдуманные реквизиты ИП (настоящие хранятся только на сервере).
func testReq() map[string]string {
	return map[string]string{"ipName": "Выдуманов Тест Тестович", "ipNameGen": "Выдуманова Теста Тестовича", "ipIin": "111111111111",
		"address": "г. Тестовск, ул. Пробная 1", "bank": "АО Тест Банк", "iik": "KZ00TEST0000000000", "bik": "TESTKZKA",
		"ipNameKk": "Выдуманов Тест Тестұлы", "ipNameKkGen": "Выдуманов Тест Тестұлының", "addressKk": "Тестовск қ., Пробная к-сі 1"}
}

func setTestReq(dir *client) {
	in := map[string]string{}
	req := testReq()
	for _, f := range reqFields {
		in[f.Key] = req[f.Tag]
	}
	dir.ok("POST", "/api/settings", in)
}

// В открытом коде не должно быть ИИН и счетов: реквизиты ИП живут только в настройках сервера.
func TestContractsNoRequisitesInCode(t *testing.T) {
	src := string(contractJSON)
	if code, err := os.ReadFile("contracts.go"); err == nil {
		src += string(code)
	}
	if m := regexp.MustCompile(`\b\d{12}\b|KZ\d{2}[0-9A-Z]{16}`).FindString(src); m != "" {
		t.Fatalf("в шаблонах или коде договоров есть ИИН или счёт: %s", m)
	}
	eq(t, "короткое имя", shortName("Выдуманов Тест Тестович"), "Выдуманов Т.Т.")
	if m := reqMissing(map[string]string{}, "ru"); len(m) != 7 {
		t.Fatalf("для русского нужны 7 реквизитов: %v", m)
	}
	r := testReq()
	r["ipIin"] = "123"
	if m := strings.Join(reqMissing(r, "kk"), ";"); m != "ИИН ИП (12 цифр)" {
		t.Fatalf("неверный ИИН ИП: %s", m)
	}
}

// Шаблон договора по программе сделки: «4+1» — договор «1+4 Китай».
func TestContractTemplateFor(t *testing.T) {
	for prog, want := range map[string]string{
		"4+1": "plus14", "4 + 1": "plus14", "Программа 4+1": "plus14", "1+4 Китай": "plus14",
		"4+6": "plus46", "1": "lang1", "Языковая программа": "lang1", "": "", "6+6": "",
	} {
		if got := contractTemplateFor(prog); got != want {
			t.Errorf("%q: %q, want %q", prog, got, want)
		}
	}
}
