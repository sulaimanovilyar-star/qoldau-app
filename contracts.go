package main

// Раздел «Договоры» (перенос из Бугмашины): договор или квитанция по шаблону, на русском или
// казахском, готовый файл Word (.docx). Тексты шаблонов перенесены из Бугмашины как есть и лежат
// в contract_templates.json (его сделал переводчик из её кода; программ «1+4 Казахстан» и
// «1+4 Турция» нет, их шаблоны не перенесены). Казахский текст — автоперевод Бугмашины: перед
// подписанием его нужно проверить.
//
// Файл Word собирается здесь же, без платных библиотек: это zip с несколькими XML внутри.
// Каждый выпущенный договор запоминается (раздел «Договоры» → история), его можно открыть снова.

import (
	"archive/zip"
	"bytes"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

//go:embed contract_templates.json
var contractJSON []byte

//go:embed assets/contract-logo.jpg
var contractLogo []byte

type cRun struct {
	T     string `json:"t"`
	B     bool   `json:"b,omitempty"`
	I     bool   `json:"i,omitempty"`
	U     bool   `json:"u,omitempty"`
	Size  int    `json:"-"` // в половинках пункта, 0 — 24 (12 pt)
	Color string `json:"-"`
}

type cBlock struct {
	K             string `json:"k"`
	Text          string `json:"text"`
	Sub           bool   `json:"sub"`
	Gender        string `json:"gender"`
	WithCandidate bool   `json:"withCandidate"`
	Runs          []cRun `json:"runs"`
	NoIndent      bool   `json:"noIndent"`
	Align         string `json:"align"`
	ClauseNo      string `json:"clauseNo"`
	Label         string `json:"label"`
}

type cTemplate struct {
	ID             string   `json:"id"`
	Title          string   `json:"title"`
	Subtitle       string   `json:"subtitle"`
	NeedsCandidate bool     `json:"needsCandidate"`
	ClientGender   string   `json:"clientGender"`
	Kind           string   `json:"kind"` // contract или receipt
	Blocks         []cBlock `json:"blocks"`
}

var contractDB struct {
	Templates []cTemplate       `json:"templates"`
	KK        map[string]string `json:"kk"`
	KKMonths  []string          `json:"kk_months"`
}

func init() {
	if err := json.Unmarshal(contractJSON, &contractDB); err != nil {
		panic("шаблоны договоров испорчены: " + err.Error())
	}
}

func contractTemplate(id string) *cTemplate {
	for i := range contractDB.Templates {
		if contractDB.Templates[i].ID == id {
			return &contractDB.Templates[i]
		}
	}
	return nil
}

// ContractFields — что вписывается в договор.
type ContractFields struct {
	ContractNo     string `json:"contract_no"`
	Date           string `json:"date"`
	ClientFio      string `json:"client_fio"`
	ClientIin      string `json:"client_iin"`
	ClientPhone    string `json:"client_phone"`
	Amount         int64  `json:"amount"`
	CandidateFio   string `json:"candidate_fio"`
	CandidateIin   string `json:"candidate_iin"`
	CandidatePhone string `json:"candidate_phone"`
	B1             int64  `json:"b1"` // бакалавриат: три платежа и их даты
	B2             int64  `json:"b2"`
	B3             int64  `json:"b3"`
	B1Date         string `json:"b1_date"`
	B2Date         string `json:"b2_date"`
	B3Date         string `json:"b3_date"`
	ReceiptNo      string `json:"receipt_no"` // квитанция
	RefContractNo  string `json:"ref_contract_no"`
	PreviouslyPaid int64  `json:"previously_paid"`
	Purpose        string `json:"purpose"`
	PaymentForm    string `json:"payment_form"` // cash, transfer, both, installment
	Bank           string `json:"installment_bank"`
	Gender         string `json:"gender"` // m или f: «именуемый» или «именуемая»; пусто — как в шаблоне
}

var digitsOnly = regexp.MustCompile(`\D`)

func (f *ContractFields) clean() {
	for _, p := range []*string{&f.ContractNo, &f.ClientFio, &f.ClientPhone, &f.CandidateFio, &f.CandidatePhone, &f.ReceiptNo, &f.RefContractNo, &f.Purpose, &f.Bank} {
		*p = trunc(strings.Join(strings.Fields(xmlSafe(*p)), " "), 200)
	}
	f.Date, f.B1Date, f.B2Date, f.B3Date = strings.TrimSpace(f.Date), strings.TrimSpace(f.B1Date), strings.TrimSpace(f.B2Date), strings.TrimSpace(f.B3Date)
	f.ClientIin = trunc(digitsOnly.ReplaceAllString(f.ClientIin, ""), 20)
	f.CandidateIin = trunc(digitsOnly.ReplaceAllString(f.CandidateIin, ""), 20)
	switch f.PaymentForm {
	case "cash", "transfer", "installment":
	default:
		f.PaymentForm = "both"
	}
	if f.Gender != "m" && f.Gender != "f" {
		f.Gender = ""
	}
}

// validate: без этих полей договор не выпускается — иначе в документ попадут «____» вместо суммы и клиента.
func (f *ContractFields) validate(t *cTemplate) []string {
	var e []string
	if f.ClientFio == "" {
		e = append(e, "ФИО клиента")
	}
	if f.Amount <= 0 {
		e = append(e, "Сумма")
	}
	if !validDay(f.Date) {
		e = append(e, "Дата")
	}
	if t.Kind == "receipt" {
		if f.ReceiptNo == "" && f.ContractNo == "" {
			e = append(e, "№ квитанции")
		}
		if f.RefContractNo == "" && f.ContractNo == "" {
			e = append(e, "№ договора-основания")
		}
		if f.PaymentForm == "installment" && f.Bank == "" {
			e = append(e, "Банк рассрочки")
		}
		return e
	}
	if f.ContractNo == "" {
		e = append(e, "№ договора")
	}
	if len(f.ClientIin) != 12 {
		e = append(e, "ИИН клиента (12 цифр)")
	}
	// у бакалавриата кандидат обязателен, в остальных договорах его ИИН проверяется, если вписан
	if t.ID == "bachelor" && f.CandidateFio == "" {
		e = append(e, "ФИО кандидата")
	}
	if (t.ID == "bachelor" || f.CandidateIin != "") && len(f.CandidateIin) != 12 {
		e = append(e, "ИИН кандидата (12 цифр)")
	}
	if t.ID == "bachelor" {
		if f.B1 <= 0 || f.B2 <= 0 || f.B3 <= 0 {
			e = append(e, "Три платежа (больше нуля)")
		} else if f.B1+f.B2+f.B3 != f.Amount {
			e = append(e, "Сумма трёх платежей должна равняться стоимости услуг")
		}
		if !validDay(f.B1Date) || !validDay(f.B2Date) || !validDay(f.B3Date) {
			e = append(e, "Даты трёх платежей")
		} else if f.B1Date < f.Date || f.B2Date < f.B1Date || f.B3Date < f.B2Date {
			e = append(e, "Даты платежей должны идти после подписания по порядку")
		}
	}
	return e
}

// ---------- текст ----------

type cDoc struct {
	t    *cTemplate
	f    ContractFields
	lang string
	req  map[string]string // реквизиты ИП из настроек сервера (reqKeys)
}

// ---------- реквизиты ИП ----------
//
// ФИО владельца ИП, ИИН, адрес и счёт не хранятся в коде: код и программа лежат в открытом
// доступе на GitHub. Директор вписывает их один раз (раздел «Договоры» → «Реквизиты ИП»),
// они хранятся только в базе сервера, как остальные настройки.

type reqField struct{ Key, Tag, Label, Hint string }

var reqFields = []reqField{
	{"contract_ip_name", "ipName", "ФИО владельца ИП", "Как в свидетельстве ИП, например: Иванов Иван Иванович"},
	{"contract_ip_name_gen", "ipNameGen", "ФИО в родительном падеже", "Для строки «в лице …», например: Иванова Ивана Ивановича"},
	{"contract_ip_iin", "ipIin", "ИИН ИП", "12 цифр"},
	{"contract_address", "address", "Адрес", "Например: г. Алматы, …"},
	{"contract_bank", "bank", "Банк", "Например: АО Kaspi Bank"},
	{"contract_iik", "iik", "ИИК (счёт)", "KZ… — 20 знаков"},
	{"contract_bik", "bik", "БИК", "Например: CASPKZKA"},
	{"contract_ip_name_kk", "ipNameKk", "ФИО на казахском", "Для договоров на казахском"},
	{"contract_ip_name_kk_gen", "ipNameKkGen", "ФИО на казахском для «… атынан»", "Например: Иванов Иван Иванұлының"},
	{"contract_address_kk", "addressKk", "Адрес на казахском", "Например: Алматы қ., …"},
}

func init() {
	for _, f := range reqFields {
		editableSettings[f.Key] = "text"
	}
}

func loadRequisites() map[string]string {
	m := map[string]string{}
	for _, f := range reqFields {
		m[f.Tag] = strings.Join(strings.Fields(xmlSafe(setting(f.Key))), " ")
	}
	return m
}

// shortName: «Иванов Иван Иванович» → «Иванов И.И.»
func shortName(full string) string {
	w := strings.Fields(full)
	if len(w) == 0 {
		return ""
	}
	s := w[0]
	if len(w) > 1 {
		s += " "
		for _, x := range w[1:] {
			s += string([]rune(x)[:1]) + "."
		}
	}
	return s
}

// reqMissing: каких реквизитов не хватает для договора на этом языке.
func reqMissing(req map[string]string, lang string) []string {
	out := []string{}
	for _, f := range reqFields {
		kk := strings.HasSuffix(f.Key, "_kk") || strings.HasSuffix(f.Key, "_kk_gen")
		if req[f.Tag] == "" && (!kk || lang == "kk") {
			out = append(out, f.Label)
		}
	}
	if v := req["ipIin"]; v != "" && !regexp.MustCompile(`^\d{12}$`).MatchString(v) {
		out = append(out, "ИИН ИП (12 цифр)")
	}
	return out
}

// missing: всё, без чего договор не выпускается: поля договора и реквизиты ИП.
func (d *cDoc) missing() []string {
	m := d.f.validate(d.t)
	if r := reqMissing(d.req, d.lang); len(r) > 0 {
		m = append(m, "реквизиты ИП ("+strings.Join(r, ", ")+") — вкладка «Реквизиты ИП»")
	}
	return m
}

// tr: перевод на казахский по словарю Бугмашины; пробелы по краям сохраняются.
func (d *cDoc) tr(s string) string {
	if d.lang != "kk" {
		return s
	}
	t := strings.TrimSpace(s)
	if v, ok := contractDB.KK[t]; ok && t != "" {
		i := strings.Index(s, t)
		return s[:i] + v + s[i+len(t):]
	}
	return s
}

func (d *cDoc) kk() bool { return d.lang == "kk" }

// groupDigits: 1250000 → «1 250 000» (неразрывные пробелы, как в Бугмашине); 0 → прочерк.
func groupDigits(n int64) string {
	if n == 0 {
		return "____________"
	}
	// fmtMoney пишет «1 250 000 ₸»; в договоре после суммы и так стоит слово «тенге»
	return strings.ReplaceAll(strings.TrimSuffix(fmtMoney(n), " ₸"), " ", "\u00a0")
}

var ruMonthsGen = []string{"января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа", "сентября", "октября", "ноября", "декабря"}

func (d *cDoc) cityDate() (string, string, string) {
	t, err := time.Parse(dayLayout, d.f.Date)
	if err != nil {
		return "__", "_______", "____"
	}
	months := ruMonthsGen
	if d.kk() && len(contractDB.KKMonths) == 12 {
		months = contractDB.KKMonths
	}
	return strconv.Itoa(t.Day()), months[t.Month()-1], strconv.Itoa(t.Year())
}

func dmy(iso string) string {
	if t, err := time.Parse(dayLayout, iso); err == nil {
		return t.Format("02.01.2006")
	}
	return "__.__.____"
}

func (d *cDoc) paymentForm() string {
	switch d.f.PaymentForm {
	case "cash":
		return d.tr("наличными")
	case "transfer":
		return d.tr("переводом")
	case "installment":
		if d.f.Bank != "" {
			return d.tr("рассрочка") + " · " + d.tr("банк") + ": " + d.f.Bank
		}
		return d.tr("рассрочка")
	}
	return d.tr("наличными / переводом")
}

var placeholderRe = regexp.MustCompile(`\{\{(\w+)\}\}`)

func or(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func (d *cDoc) resolve(text string) string {
	f := d.f
	m := map[string]string{
		"contractNo":     or(f.ContractNo, "___"),
		"receiptNo":      or(f.ReceiptNo, or(f.ContractNo, "___")),
		"refContractNo":  or(f.RefContractNo, or(f.ContractNo, "___")),
		"clientFio":      or(f.ClientFio, "____________________"),
		"clientPhone":    or(f.ClientPhone, "____________"),
		"amount":         groupDigits(f.Amount),
		"amountWords":    "________________",
		"previouslyPaid": "0",
		"totalPaid":      "0",
		"purpose":        or(f.Purpose, "—"),
		"paymentForm":    d.paymentForm(),
	}
	for _, rf := range reqFields {
		m[rf.Tag] = or(d.req[rf.Tag], "____________")
	}
	m["ipShort"] = or(shortName(d.req["ipName"]), "____________")
	m["ipShortKk"] = or(shortName(or(d.req["ipNameKk"], d.req["ipName"])), "____________")
	if f.Amount > 0 {
		m["amountWords"] = numWordsRu(f.Amount, true)
	}
	if f.PreviouslyPaid > 0 {
		m["previouslyPaid"] = groupDigits(f.PreviouslyPaid)
	}
	if f.Amount+f.PreviouslyPaid > 0 {
		m["totalPaid"] = groupDigits(f.Amount + f.PreviouslyPaid)
	}
	return placeholderRe.ReplaceAllStringFunc(d.tr(text), func(s string) string {
		if v, ok := m[s[2:len(s)-2]]; ok {
			return v
		}
		return s
	})
}

func (d *cDoc) introRuns(gender string, withCandidate bool) []cRun {
	f := d.f
	fio, iin := or(f.ClientFio, "____________________"), or(f.ClientIin, "____________")
	cfio, ciin := or(f.CandidateFio, "____________________"), or(f.CandidateIin, "____________")
	bu := func(s string) cRun { return cRun{T: s, B: true, U: true} }
	b := func(s string) cRun { return cRun{T: s, B: true} }
	r := func(s string) cRun { return cRun{T: s} }
	if d.kk() {
		runs := []cRun{r("Жеке кәсіпкер "), b(d.resolve("{{ipNameKk}}")),
			r(d.resolve(", «Qoldau GROUP» ЖК мемлекеттік тіркеу туралы куәлігі негізінде әрекет етуші, ЖСН {{ipIin}}, бұдан әрі «")), b("Орындаушы"),
			r("» деп аталады, бір тараптан, және "), bu(fio), r(", ЖСН "), bu(iin), r(", бұдан әрі «"), b("Тапсырыс беруші"), r("» деп аталады")}
		if withCandidate {
			runs = append(runs, r(", Кандидат "), bu(cfio), r(" (ЖСН "), bu(ciin), r(") мүддесінде әрекет етеді"))
		}
		return append(runs, r(", бірлесіп «"), b("Тараптар"), r("» деп аталады, осы Шартты төмендегілер туралы жасады:"))
	}
	named, acting := "именуемый", ", действующий в интересах Кандидата "
	if gender == "f" {
		named, acting = "именуемая", ", действующая в интересах Кандидата "
	}
	runs := []cRun{r("Индивидуальный предприниматель "), b(d.resolve("{{ipName}}")),
		r(d.resolve(", действующий на основании свидетельства о государственной регистрации ИП «Qoldau GROUP», ИИН {{ipIin}}, именуемый в дальнейшем «")), b("Исполнитель"),
		r("», с одной стороны, и "), bu(fio), r(", ИИН "), bu(iin), r(", " + named + " в дальнейшем «"), b("Заказчик"), r("»")}
	if withCandidate {
		runs = append(runs, r(acting), bu(cfio), r(" (ИИН "), bu(ciin), r(")"))
	}
	return append(runs, r(", совместно именуемые «"), b("Стороны"), r("», заключили настоящий Договор о нижеследующем:"))
}

// priceRuns: «100 000 (сто тысяч) тенге». В Бугмашине было «(Сто тысяч тенге) тенге» — слово повторялось.
func (d *cDoc) priceRuns(clause string) []cRun {
	words := "________________"
	if d.f.Amount > 0 {
		words = numWordsRu(d.f.Amount, false)
	}
	first, last := clause+" Общая стоимость услуг по настоящему Договору составляет ", ") тенге."
	if d.kk() {
		first, last = clause+" Осы Шарт бойынша қызметтердің жалпы құны ", ") теңгені құрайды."
	}
	return []cRun{{T: first}, {T: groupDigits(d.f.Amount), B: true, U: true}, {T: " ("}, {T: words, B: true, U: true}, {T: last}}
}

// splitPayments3: три платежа по договору (3/7, затем пополам), округление до 10 000 ₸ — как в Бугмашине.
func splitPayments3(amount int64) [3]int64 {
	if amount <= 0 {
		return [3]int64{}
	}
	round := func(x float64) int64 { return int64(x/10000+0.5) * 10000 }
	p1 := round(float64(amount) * 3 / 7)
	p2 := round(float64(amount-p1) / 2)
	return [3]int64{p1, p2, amount - p1 - p2}
}

func (d *cDoc) split3Lines() []string {
	p := splitPayments3(d.f.Amount)
	if d.kk() {
		return []string{"— " + groupDigits(p[0]) + " теңге — Шартқа қол қойылған сәтте;", "— " + groupDigits(p[1]) + " теңге — шақыру алынғаннан кейін;", "— " + groupDigits(p[2]) + " теңге — виза алынғаннан кейін."}
	}
	return []string{"— " + groupDigits(p[0]) + " тенге — в момент подписания Договора;", "— " + groupDigits(p[1]) + " тенге — после получения приглашения;", "— " + groupDigits(p[2]) + " тенге — после получения визы."}
}

func (d *cDoc) bachelorLines() []string {
	f := d.f
	return []string{
		"— " + groupDigits(f.B1) + " тенге — после подписания настоящего Договора, не позднее " + dmy(f.B1Date) + ";",
		"— " + groupDigits(f.B2) + " тенге — после получения подтверждения о зачислении / Admission Notice, не позднее " + dmy(f.B2Date) + ";",
		"— " + groupDigits(f.B3) + " тенге — после получения документов, необходимых для оформления студенческой визы, не позднее " + dmy(f.B3Date) + ".",
	}
}

var executorLines = [][2]string{
	{"", "ИП «QOLDAU GROUP», в лице {{ipNameGen}}"},
	{"ИИН: ", "{{ipIin}}"},
	{"Адрес: ", "{{address}}"},
	{"Банк: ", "{{bank}}"},
	{"ИИК: ", "{{iik}}    БИК: {{bik}}"},
}

// ---------- абзацы: общий вид для Word и для предпросмотра ----------

type cPara struct {
	Style  string // title, sub, section, party, body, kv, hr, tab, space
	Runs   []cRun
	Right  []cRun // для tab: текст у правого края
	Align  string // both, center, left, right
	Indent bool
	Before int // интервал перед абзацем, twips (0 — по стилю)
}

func (d *cDoc) paras() []cPara {
	var out []cPara
	body := func(runs []cRun, indent bool, align string) cPara {
		if align == "" || align == "justify" {
			align = "both"
		}
		return cPara{Style: "body", Runs: runs, Indent: indent, Align: align}
	}
	kv := func(label, value string, underline bool) cPara {
		v := value
		if strings.TrimSpace(v) == "" {
			v, underline = "____________________", false
		}
		var runs []cRun
		if label != "" {
			runs = append(runs, cRun{T: label, B: true})
		}
		return cPara{Style: "kv", Align: "left", Runs: append(runs, cRun{T: v, B: underline, U: underline})}
	}
	resolveRuns := func(rs []cRun) []cRun {
		out := make([]cRun, len(rs))
		for i, r := range rs {
			r.T = d.resolve(r.T)
			out[i] = r
		}
		return out
	}
	for _, b := range d.t.Blocks {
		switch b.K {
		case "title":
			st := "title"
			if b.Sub {
				st = "sub"
			}
			out = append(out, cPara{Style: st, Align: "center", Runs: []cRun{{T: d.resolve(b.Text), B: true}}})
		case "hr":
			out = append(out, cPara{Style: "hr"})
		case "cityDate":
			dd, mm, yy := d.cityDate()
			suffix := "г."
			if d.kk() {
				suffix = "ж."
			}
			out = append(out, cPara{Style: "tab", Before: 200, Runs: []cRun{{T: d.tr("г. Алматы"), B: true}}, Right: []cRun{{T: "«" + dd + "» " + mm + " " + yy + " " + suffix, B: true}}})
		case "intro":
			g := b.Gender
			if d.f.Gender != "" {
				g = d.f.Gender
			}
			out = append(out, body(d.introRuns(g, b.WithCandidate), true, ""))
		case "section":
			out = append(out, cPara{Style: "section", Align: "center", Runs: []cRun{{T: d.tr(b.Text), B: true}}})
		case "p":
			out = append(out, body(resolveRuns(b.Runs), !b.NoIndent, b.Align))
		case "price":
			out = append(out, body(d.priceRuns(b.ClauseNo), true, ""))
		case "paymentSplit3":
			for _, l := range d.split3Lines() {
				out = append(out, body([]cRun{{T: l}}, true, ""))
			}
		case "bachelorPayments":
			for _, l := range d.bachelorLines() {
				out = append(out, body([]cRun{{T: l}}, true, ""))
			}
		case "partyExecutor":
			out = append(out, cPara{Style: "party", Runs: []cRun{{T: d.tr("ИСПОЛНИТЕЛЬ"), B: true}}})
			for _, l := range executorLines {
				out = append(out, kv(d.tr(l[0]), d.resolve(l[1]), false))
			}
		case "partyClient":
			out = append(out, cPara{Style: "party", Runs: []cRun{{T: d.tr("ЗАКАЗЧИК"), B: true}}})
			out = append(out, kv(d.tr("ФИО: "), d.f.ClientFio, true), kv(d.tr("ИИН: "), d.f.ClientIin, true), kv(d.tr("Телефон: "), d.f.ClientPhone, true))
			if b.WithCandidate {
				out = append(out, cPara{Style: "party", Runs: []cRun{{T: d.tr("КАНДИДАТ"), B: true}}})
				out = append(out, kv(d.tr("ФИО: "), d.f.CandidateFio, true), kv(d.tr("ИИН: "), d.f.CandidateIin, true), kv(d.tr("Телефон: "), d.f.CandidatePhone, true))
			}
		case "signature":
			gray := func(s string) cRun { return cRun{T: s, I: true, Size: 22, Color: "555555"} }
			out = append(out, cPara{Style: "space", Before: 360},
				cPara{Style: "tab", Runs: []cRun{{T: d.tr("Исполнитель _______________________"), B: true}}, Right: []cRun{{T: d.tr("Заказчик _______________________"), B: true}}},
				cPara{Style: "tab", Runs: []cRun{gray(d.resolve("/ {{ipShort}} /"))}, Right: []cRun{gray("/ ___________________ /")}})
		case "kv":
			out = append(out, cPara{Style: "kv", Align: "left", Runs: append([]cRun{{T: d.tr(b.Label) + " ", B: true}}, resolveRuns(b.Runs)...)})
		case "receiptSig":
			s22 := func(s string) cRun { return cRun{T: s, Size: 22} }
			sig := cRun{T: d.tr("подпись"), I: true, Size: 20, Color: "555555"}
			out = append(out, cPara{Style: "space", Before: 320},
				cPara{Style: "tab", Runs: []cRun{{T: d.tr("Принял оплату:"), B: true}}, Right: []cRun{{T: d.tr("Плательщик:"), B: true}}},
				cPara{Style: "tab", Runs: []cRun{s22(d.resolve("ИП «QOLDAU GROUP», {{ipShort}}"))}, Right: []cRun{s22(or(d.f.ClientFio, "____________________"))}},
				cPara{Style: "tab", Before: 200, Runs: []cRun{s22("________________________")}, Right: []cRun{s22("________________________")}},
				cPara{Style: "tab", Runs: []cRun{sig}, Right: []cRun{sig}})
		}
	}
	return out
}

func (d *cDoc) number() string {
	if d.t.Kind == "receipt" {
		return or(d.f.ReceiptNo, d.f.ContractNo)
	}
	return d.f.ContractNo
}

func (d *cDoc) docName() string {
	if d.t.Kind == "receipt" {
		return d.tr("Квитанция")
	}
	return d.tr("Договор")
}

var badFileChars = regexp.MustCompile(`[\\/:*?"<>|]+`)

func (d *cDoc) fileName() string {
	no := badFileChars.ReplaceAllString(or(d.number(), "б_н"), "_")
	fio := strings.TrimSpace(badFileChars.ReplaceAllString(or(d.f.ClientFio, "Заказчик"), ""))
	name := d.docName() + " №" + no + " " + fio + " " + or(d.f.Date, todayS())
	if d.kk() {
		name += " KZ"
	}
	return name + ".docx"
}

// ---------- сумма прописью ----------

var (
	nwUnits    = []string{"", "один", "два", "три", "четыре", "пять", "шесть", "семь", "восемь", "девять"}
	nwUnitsF   = []string{"", "одна", "две", "три", "четыре", "пять", "шесть", "семь", "восемь", "девять"}
	nwTeens    = []string{"десять", "одиннадцать", "двенадцать", "тринадцать", "четырнадцать", "пятнадцать", "шестнадцать", "семнадцать", "восемнадцать", "девятнадцать"}
	nwTens     = []string{"", "", "двадцать", "тридцать", "сорок", "пятьдесят", "шестьдесят", "семьдесят", "восемьдесят", "девяносто"}
	nwHundreds = []string{"", "сто", "двести", "триста", "четыреста", "пятьсот", "шестьсот", "семьсот", "восемьсот", "девятьсот"}
)

func ruPlural(n int64, one, few, many string) string {
	m100, m10 := n%100, n%10
	switch {
	case m100 > 10 && m100 < 20:
		return many
	case m10 == 1:
		return one
	case m10 >= 2 && m10 <= 4:
		return few
	}
	return many
}

func nwGroup(n int64, fem bool) []string {
	var out []string
	h, t, u := n/100, n%100/10, n%10
	if h > 0 {
		out = append(out, nwHundreds[h])
	}
	if t == 1 {
		return append(out, nwTeens[u])
	}
	if t > 0 {
		out = append(out, nwTens[t])
	}
	if u > 0 {
		if fem {
			out = append(out, nwUnitsF[u])
		} else {
			out = append(out, nwUnits[u])
		}
	}
	return out
}

// numWordsRu: 1 250 000 → «один миллион двести пятьдесят тысяч»; withTenge — «Один миллион … тенге» (с заглавной).
func numWordsRu(n int64, withTenge bool) string {
	if n < 0 {
		n = -n
	}
	var parts []string
	if n == 0 {
		parts = []string{"ноль"}
	}
	for _, g := range []struct {
		div            int64
		one, few, many string
		fem            bool
	}{{1_000_000_000_000, "триллион", "триллиона", "триллионов", false}, {1_000_000_000, "миллиард", "миллиарда", "миллиардов", false},
		{1_000_000, "миллион", "миллиона", "миллионов", false}, {1_000, "тысяча", "тысячи", "тысяч", true}} {
		if k := n / g.div % 1000; k > 0 {
			parts = append(append(parts, nwGroup(k, g.fem)...), ruPlural(k, g.one, g.few, g.many))
		}
	}
	parts = append(parts, nwGroup(n%1000, false)...)
	s := strings.Join(parts, " ")
	if !withTenge {
		return s
	}
	s += " тенге"
	r := []rune(s)
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

// ---------- Word (.docx) ----------

func xmlSafe(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' || r == '\r' || r >= 0x20 && r != 0xFFFE && r != 0xFFFF {
			return r
		}
		return -1
	}, s)
}

func xmlEsc(s string) string {
	var b bytes.Buffer
	for _, r := range xmlSafe(s) {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

const textWidth = 11906 - 1417 - 850 // ширина текста на A4 при полях 25 и 15 мм

func wRun(r cRun) string {
	var p strings.Builder
	if r.B {
		p.WriteString("<w:b/>")
	}
	if r.I {
		p.WriteString("<w:i/>")
	}
	if r.Color != "" {
		p.WriteString(`<w:color w:val="` + r.Color + `"/>`)
	}
	if r.Size > 0 {
		fmt.Fprintf(&p, `<w:sz w:val="%d"/><w:szCs w:val="%d"/>`, r.Size, r.Size)
	}
	if r.U {
		p.WriteString(`<w:u w:val="single"/>`)
	}
	rpr := ""
	if p.Len() > 0 {
		rpr = "<w:rPr>" + p.String() + "</w:rPr>"
	}
	return `<w:r>` + rpr + `<w:t xml:space="preserve">` + xmlEsc(r.T) + `</w:t></w:r>`
}

// wPara: абзац Word. compact — плотнее (квитанция помещается на одну страницу).
func wPara(p cPara, compact bool) string {
	var pp strings.Builder
	size := 0
	before, after, line := 80, 80, 320
	switch p.Style {
	case "title":
		pp.WriteString("<w:keepNext/><w:keepLines/>")
		size = 30
	case "sub":
		pp.WriteString("<w:keepNext/><w:keepLines/>")
	case "section":
		pp.WriteString("<w:keepNext/><w:keepLines/>")
		before, after, size = 280, 140, 26
	case "party":
		pp.WriteString("<w:keepNext/>")
		before = 200
	case "body":
		pp.WriteString("<w:keepLines/><w:widowControl/>")
		line = 360
	case "kv":
		pp.WriteString("<w:keepLines/><w:widowControl/>")
		before, after = 40, 40
	case "tab":
		pp.WriteString("<w:keepLines/>")
		before, after = 80, 80
	case "space":
		before, after = 0, 0
	}
	if p.Style == "hr" {
		pp.WriteString(`<w:pBdr><w:bottom w:val="single" w:sz="6" w:space="1" w:color="1F2937"/></w:pBdr>`)
	}
	if p.Style == "tab" {
		fmt.Fprintf(&pp, `<w:tabs><w:tab w:val="right" w:pos="%d"/></w:tabs>`, textWidth)
	}
	if p.Before > 0 {
		before = p.Before
	}
	if compact {
		before, after, line = before*2/3, after*2/3, line*5/6
	}
	fmt.Fprintf(&pp, `<w:spacing w:before="%d" w:after="%d" w:line="%d" w:lineRule="auto"/>`, before, after, line)
	if p.Indent {
		pp.WriteString(`<w:ind w:firstLine="567"/>`)
	}
	if p.Align != "" {
		pp.WriteString(`<w:jc w:val="` + p.Align + `"/>`)
	}
	var b strings.Builder
	b.WriteString("<w:p><w:pPr>" + pp.String() + "</w:pPr>")
	for _, r := range p.Runs {
		if size > 0 && r.Size == 0 {
			r.Size = size
		}
		b.WriteString(wRun(r))
	}
	if p.Style == "tab" {
		b.WriteString("<w:r><w:tab/></w:r>")
		for _, r := range p.Right {
			b.WriteString(wRun(r))
		}
	}
	b.WriteString("</w:p>")
	return b.String()
}

const (
	wNS    = `xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"`
	xmlHdr = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"
)

func (d *cDoc) docx() ([]byte, error) {
	var body strings.Builder
	for _, p := range d.paras() {
		body.WriteString(wPara(p, d.t.Kind == "receipt"))
	}
	// логотип в шапке: ширина 110 точек, высота по пропорциям картинки
	cx, cy := 110*9525, 50*9525
	if c, _, err := image.DecodeConfig(bytes.NewReader(contractLogo)); err == nil && c.Width > 0 {
		cy = cx * c.Height / c.Width
	}
	header := fmt.Sprintf(`<w:hdr %s xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture"><w:p><w:pPr><w:pBdr><w:bottom w:val="single" w:sz="6" w:space="6" w:color="1F2937"/></w:pBdr><w:tabs><w:tab w:val="right" w:pos="%d"/></w:tabs><w:spacing w:after="80"/></w:pPr>`+
		`<w:r><w:drawing><wp:inline distT="0" distB="0" distL="0" distR="0"><wp:extent cx="%d" cy="%d"/><wp:docPr id="1" name="Qoldau"/><a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture"><pic:pic><pic:nvPicPr><pic:cNvPr id="1" name="logo.jpg"/><pic:cNvPicPr/></pic:nvPicPr><pic:blipFill><a:blip r:embed="rId1"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill><pic:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr></pic:pic></a:graphicData></a:graphic></wp:inline></w:drawing></w:r>`+
		`<w:r><w:tab/></w:r>%s</w:p></w:hdr>`, wNS, textWidth, cx, cy, cx, cy, wRun(cRun{T: d.tr("ИП «QOLDAU GROUP»"), B: true, Size: 20, Color: "555555"}))
	gray := func(s string, it bool) string { return wRun(cRun{T: s, I: it, Size: 18, Color: "777777"}) }
	// номер страницы — поле Word; у каждой его части свой размер, иначе после пересчёта цифра крупнее текста
	field := func(instr string) string {
		rpr := `<w:rPr><w:color w:val="777777"/><w:sz w:val="18"/><w:szCs w:val="18"/></w:rPr>`
		return `<w:r>` + rpr + `<w:fldChar w:fldCharType="begin"/></w:r><w:r>` + rpr + `<w:instrText xml:space="preserve"> ` + instr + ` </w:instrText></w:r>` +
			`<w:r>` + rpr + `<w:fldChar w:fldCharType="separate"/></w:r><w:r>` + rpr + `<w:t>1</w:t></w:r><w:r>` + rpr + `<w:fldChar w:fldCharType="end"/></w:r>`
	}
	footer := `<w:ftr ` + wNS + `><w:p><w:pPr><w:pBdr><w:top w:val="single" w:sz="4" w:space="6" w:color="B0B0B0"/></w:pBdr><w:spacing w:before="80"/><w:jc w:val="center"/></w:pPr>` +
		gray(d.tr("Страница")+" ", false) + field("PAGE") + gray(" "+d.tr("из")+" ", false) + field("NUMPAGES") + gray("    •    ", false) + gray(d.docName()+" №"+or(d.number(), "б/н"), true) + `</w:p></w:ftr>`
	document := `<w:document ` + wNS + `><w:body>` + body.String() +
		`<w:sectPr><w:headerReference w:type="default" r:id="rId3"/><w:footerReference w:type="default" r:id="rId4"/><w:pgSz w:w="11906" w:h="16838"/>` +
		`<w:pgMar w:top="1134" w:right="850" w:bottom="1134" w:left="1417" w:header="567" w:footer="567" w:gutter="0"/></w:sectPr></w:body></w:document>`
	lang := "ru-RU"
	if d.kk() {
		lang = "kk-KZ"
	}
	styles := `<w:styles ` + wNS + `><w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="Times New Roman" w:hAnsi="Times New Roman" w:eastAsia="Times New Roman" w:cs="Times New Roman"/><w:sz w:val="24"/><w:szCs w:val="24"/><w:lang w:val="` + lang + `"/></w:rPr></w:rPrDefault><w:pPrDefault><w:pPr><w:spacing w:after="0"/></w:pPr></w:pPrDefault></w:docDefaults>` +
		`<w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/></w:style></w:styles>`
	title := d.tr(d.t.Title)
	files := []struct{ name, body string }{
		{"[Content_Types].xml", `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Default Extension="jpg" ContentType="image/jpeg"/>` +
			`<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/><Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/>` +
			`<Override PartName="/word/settings.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.settings+xml"/><Override PartName="/word/header1.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.header+xml"/>` +
			`<Override PartName="/word/footer1.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.footer+xml"/><Override PartName="/docProps/core.xml" ContentType="application/vnd.openxmlformats-package.core-properties+xml"/></Types>`},
		{"_rels/.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties" Target="docProps/core.xml"/></Relationships>`},
		{"docProps/core.xml", `<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:dcterms="http://purl.org/dc/terms/" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"><dc:title>` + xmlEsc(title) + `</dc:title><dc:creator>Qoldau</dc:creator><dcterms:created xsi:type="dcterms:W3CDTF">` + time.Now().UTC().Format("2006-01-02T15:04:05Z") + `</dcterms:created></cp:coreProperties>`},
		{"word/document.xml", document},
		{"word/styles.xml", styles},
		{"word/settings.xml", `<w:settings ` + wNS + `><w:defaultTabStop w:val="708"/></w:settings>`},
		{"word/header1.xml", header},
		{"word/footer1.xml", footer},
		{"word/_rels/document.xml.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/settings" Target="settings.xml"/>` +
			`<Relationship Id="rId3" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/header" Target="header1.xml"/><Relationship Id="rId4" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/footer" Target="footer1.xml"/></Relationships>`},
		{"word/_rels/header1.xml.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="media/logo.jpg"/></Relationships>`},
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, f := range files {
		w, err := z.Create(f.name)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write([]byte(xmlHdr + f.body)); err != nil {
			return nil, err
		}
	}
	if w, err := z.Create("word/media/logo.jpg"); err != nil {
		return nil, err
	} else if _, err := w.Write(contractLogo); err != nil {
		return nil, err
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ---------- предпросмотр на странице ----------

func hRuns(rs []cRun) string {
	var b strings.Builder
	for _, r := range rs {
		s := xmlEsc(r.T)
		if r.U {
			s = "<u>" + s + "</u>"
		}
		if r.I {
			s = "<i>" + s + "</i>"
		}
		if r.B {
			s = "<b>" + s + "</b>"
		}
		if r.Color != "" || r.Size > 0 {
			s = `<span class="cg">` + s + `</span>`
		}
		b.WriteString(s)
	}
	return b.String()
}

func (d *cDoc) html() string {
	var b strings.Builder
	b.WriteString(`<div class="cdoc"><div class="ctop"><b>QOLDAU STUDY</b><span>` + xmlEsc(d.tr("ИП «QOLDAU GROUP»")) + `</span></div>`)
	for _, p := range d.paras() {
		switch p.Style {
		case "hr":
			b.WriteString("<hr>")
		case "space":
			b.WriteString(`<div class="csp"></div>`)
		case "tab":
			b.WriteString(`<div class="ctab"><span>` + hRuns(p.Runs) + `</span><span>` + hRuns(p.Right) + `</span></div>`)
		default:
			cls := "c-" + p.Style
			if p.Indent {
				cls += " cind"
			}
			if p.Align != "" {
				cls += " ca-" + p.Align
			}
			b.WriteString(`<p class="` + cls + `">` + hRuns(p.Runs) + `</p>`)
		}
	}
	b.WriteString("</div>")
	return b.String()
}

// ---------- API ----------

type contractIn struct {
	ID       int64          `json:"id"` // перевыпуск сохранённого договора
	Template string         `json:"template"`
	Lang     string         `json:"lang"`
	DealID   *int64         `json:"deal_id"`
	Unlink   bool           `json:"unlink"` // «Не привязывать к сделке» у сохранённого договора: связь со сделкой снимается
	Fields   ContractFields `json:"fields"`
}

func readContract(r *http.Request) (*cDoc, *contractIn, error) {
	var in contractIn
	if readJSON(r, &in) != nil {
		return nil, nil, errors.New("Неверные данные")
	}
	t := contractTemplate(in.Template)
	if t == nil {
		return nil, nil, errors.New("Выбери шаблон")
	}
	if in.Lang != "kk" || t.ID == "bachelor" { // «Бакалавра» есть только на русском, как в Бугмашине
		in.Lang = "ru"
	}
	in.Fields.clean()
	return &cDoc{t: t, f: in.Fields, lang: in.Lang, req: loadRequisites()}, &in, nil
}

func hContractTemplates(w http.ResponseWriter, r *http.Request, u *User) {
	out := []map[string]any{}
	for _, t := range contractDB.Templates {
		out = append(out, map[string]any{"id": t.ID, "title": t.Title, "subtitle": t.Subtitle, "kind": t.Kind, "needs_candidate": t.NeedsCandidate, "gender": t.ClientGender, "ru_only": t.ID == "bachelor"})
	}
	req := loadRequisites()
	fields := []map[string]string{}
	for _, f := range reqFields {
		fields = append(fields, map[string]string{"key": f.Key, "label": f.Label, "hint": f.Hint, "value": req[f.Tag]})
	}
	writeJSON(w, map[string]any{"templates": out, "requisites": fields, "req_missing": reqMissing(req, "ru"), "req_missing_kk": reqMissing(req, "kk")})
}

func hContractPreview(w http.ResponseWriter, r *http.Request, u *User) {
	d, _, err := readContract(r)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	words := ""
	if d.f.Amount > 0 {
		words = numWordsRu(d.f.Amount, true)
	}
	writeJSON(w, map[string]any{"html": d.html(), "missing": d.missing(), "file": d.fileName(), "words": words, "lang": d.lang})
}

// hSaveContract: проверить поля и запомнить договор (новый или исправленный). Файл потом
// скачивается обычной ссылкой GET /api/contracts/{id}/docx — так надёжнее в окне программы.
func hSaveContract(w http.ResponseWriter, r *http.Request, u *User) {
	d, in, err := readContract(r)
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	if miss := d.missing(); len(miss) > 0 {
		fail(w, 400, "Не заполнено: "+strings.Join(miss, ", "))
		return
	}
	if in.DealID != nil {
		var x int64
		if db.QueryRow(`SELECT id FROM deals WHERE id=?`, *in.DealID).Scan(&x) != nil {
			in.DealID = nil
		}
	}
	fj, _ := json.Marshal(d.f)
	id := in.ID
	if id > 0 {
		unlink := in.Unlink && in.DealID == nil
		res, err := db.Exec(`UPDATE contracts SET template=?,lang=?,number=?,client=?,amount=?,fields=?,deal_id=CASE WHEN ? THEN NULL ELSE COALESCE(?,deal_id) END,updated_at=? WHERE id=?`,
			d.t.ID, d.lang, d.number(), d.f.ClientFio, d.f.Amount, string(fj), unlink, in.DealID, nowS(), id)
		if unlink {
			db.Exec(`DELETE FROM deal_plan WHERE contract_id=?`, id) // график, который составил этот договор, уходит вместе со связью
		}
		if err != nil {
			fail(w, 500, "Договор не сохранился: "+err.Error())
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			id = 0 // запись удалили — сохраняем как новую
		}
	}
	if id == 0 {
		res, err := db.Exec(`INSERT INTO contracts(deal_id,template,lang,number,client,amount,fields,created_by,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?)`,
			in.DealID, d.t.ID, d.lang, d.number(), d.f.ClientFio, d.f.Amount, string(fj), u.ID, nowS(), nowS())
		if err != nil {
			fail(w, 500, "Договор не сохранился: "+err.Error())
			return
		}
		id, _ = res.LastInsertId()
	}
	plan := "" // договор «Бакалавриат» по сделке сам составляет её график оплаты (dealcard.go)
	if in.DealID != nil {
		plan = planFromContract(*in.DealID, id, &d.f, d.t.ID)
	}
	writeJSON(w, map[string]any{"id": id, "file": d.fileName(), "url": "/api/contracts/" + strconv.FormatInt(id, 10) + "/docx", "plan": plan})
}

// hContractFile: файл Word сохранённого договора (собирается заново из сохранённых полей).
func hContractFile(w http.ResponseWriter, r *http.Request, u *User) {
	var tpl, lang, fields string
	if db.QueryRow(`SELECT template,lang,fields FROM contracts WHERE id=?`, pathID(r)).Scan(&tpl, &lang, &fields) != nil {
		fail(w, 404, "Договор не найден")
		return
	}
	t := contractTemplate(tpl)
	if t == nil {
		fail(w, 404, "Шаблона этого договора больше нет")
		return
	}
	d := &cDoc{t: t, lang: lang, req: loadRequisites()}
	if miss := reqMissing(d.req, lang); len(miss) > 0 {
		fail(w, 400, "Не заполнены реквизиты ИП: "+strings.Join(miss, ", ")+". «Договоры» → «Реквизиты ИП».")
		return
	}
	if json.Unmarshal([]byte(fields), &d.f) != nil {
		fail(w, 500, "Поля договора испорчены")
		return
	}
	data, err := d.docx()
	if err != nil {
		fail(w, 500, "Файл не собрался: "+err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(d.fileName()))
	w.Header().Set("Cache-Control", "no-store")
	w.Write(data)
}

type contractRow struct {
	ID        int64           `json:"id"`
	DealID    *int64          `json:"deal_id"`
	Template  string          `json:"template"`
	Title     string          `json:"title"`
	Lang      string          `json:"lang"`
	Number    string          `json:"number"`
	Client    string          `json:"client"`
	Amount    int64           `json:"amount"`
	Fields    json.RawMessage `json:"fields,omitempty"`
	By        string          `json:"by"`
	CreatedAt string          `json:"created_at"`
	UpdatedAt string          `json:"updated_at"`
}

func hContracts(w http.ResponseWriter, r *http.Request, u *User) {
	q := r.URL.Query()
	where, args := "1=1", []any{}
	if v := q.Get("deal"); v != "" {
		where, args = where+" AND c.deal_id=?", append(args, v)
	}
	if v := strings.TrimSpace(q.Get("q")); v != "" {
		where, args = where+" AND (c.client LIKE ? OR c.number LIKE ?)", append(args, "%"+v+"%", "%"+v+"%")
	}
	rows, err := db.Query(`SELECT c.id,c.deal_id,c.template,c.lang,c.number,c.client,c.amount,c.fields,COALESCE(u.name,''),c.created_at,c.updated_at
		FROM contracts c LEFT JOIN users u ON u.id=c.created_by WHERE `+where+` ORDER BY c.id DESC LIMIT 500`, args...)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer rows.Close()
	out := []contractRow{}
	for rows.Next() {
		var c contractRow
		var deal sql.NullInt64
		var fields string
		rows.Scan(&c.ID, &deal, &c.Template, &c.Lang, &c.Number, &c.Client, &c.Amount, &fields, &c.By, &c.CreatedAt, &c.UpdatedAt)
		if deal.Valid {
			c.DealID = &deal.Int64
		}
		c.Fields = json.RawMessage(fields)
		if t := contractTemplate(c.Template); t != nil {
			c.Title = t.Title
		}
		out = append(out, c)
	}
	writeJSON(w, out)
}

func hDeleteContract(w http.ResponseWriter, r *http.Request, u *User) {
	res, _ := db.Exec(`DELETE FROM contracts WHERE id=?`, pathID(r))
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, 404, "Договор не найден")
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

// contractTemplateFor: какой шаблон подходит программе сделки (пусто — выбрать вручную).
func contractTemplateFor(program string) string {
	p := strings.ToLower(program)
	c := strings.Join(strings.Fields(p), "") // «4 + 1» → «4+1»
	switch {
	case normalizeProgram(program) == "4+6":
		return "plus46"
	case strings.Contains(c, "1+4") || strings.Contains(c, "4+1"):
		// программа «4+1» в сделках — это тот же договор «1+4 Китай» (Iliyar, 2026-12-11)
		return "plus14"
	case strings.Contains(p, "бакалавр"):
		return "bachelor"
	case strings.Contains(p, "чунцин") || strings.Contains(p, "бизнес"):
		return "chinaBiz04"
	case strings.Contains(p, "полное"):
		return "chinaFull"
	case strings.Contains(p, "восстановл"):
		return "restoration"
	case normalizeProgram(program) == "1" || strings.Contains(p, "язык"):
		return "lang1"
	}
	return ""
}

// hContractPrefill: поля договора и квитанции из сделки.
func hContractPrefill(w http.ResponseWriter, r *http.Request, u *User) {
	id, _ := strconv.ParseInt(r.URL.Query().Get("deal"), 10, 64)
	d, err := loadDeal(id)
	if err != nil {
		fail(w, 404, "Сделка не найдена")
		return
	}
	f := ContractFields{ContractNo: d.ContractNo, Date: todayS(), ClientFio: d.Client, ClientPhone: d.Phone, Amount: d.Amount, RefContractNo: d.ContractNo, PaymentForm: "both"}
	if d.StudentID != nil {
		if s, err := loadStudent(*d.StudentID); err == nil {
			f.CandidateFio = s.Name
		}
	}
	rec := f
	rec.Amount, rec.ReceiptNo = 0, ""
	if n := len(d.Payments); n > 0 {
		last := d.Payments[n-1]
		for _, p := range d.Payments {
			if p.Date > last.Date || p.Date == last.Date && p.ID > last.ID {
				last = p
			}
		}
		rec.Amount, rec.Date = last.Amount, or(last.Date, todayS())
		rec.PreviouslyPaid = d.LegacyPaid
		for _, p := range d.Payments {
			if p.ID != last.ID {
				rec.PreviouslyPaid += p.Amount
			}
		}
		switch {
		case last.Installment:
			rec.PaymentForm = "installment"
		case strings.Contains(strings.ToLower(last.Method), "нал") || last.Method == "cash":
			rec.PaymentForm = "cash"
		case last.Method != "":
			rec.PaymentForm = "transfer"
		}
		rec.Purpose = "Оплата по договору"
		if d.ContractNo != "" {
			rec.Purpose += " №" + d.ContractNo
		}
	}
	writeJSON(w, map[string]any{"contract": f, "receipt": rec, "template": contractTemplateFor(d.Program), "deal_id": d.ID})
}
