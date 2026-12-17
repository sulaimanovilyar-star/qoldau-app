package main

import (
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Реестр договоров: все номера по порядку, начиная с №1. Строки берутся из сделок, поэтому новый
// договор попадает сюда сам, как только у сделки появился номер. Номер, для которого в программе нет
// сделки, — «не найден»: договор не внесли, потеряли или номер пропустили.

type regDeal struct {
	ID      int64  `json:"id"`
	Date    string `json:"date"`
	Client  string `json:"client"`
	Manager string `json:"manager"`
	Program string `json:"program"`
	Amount  int64  `json:"amount"`
	Where   string `json:"where"` // main | archive | refunds — вкладка «Продаж», где сделка
	File    string `json:"file"`  // где файл договора: student, client, made; "" — файла нет
}

type regRow struct {
	No    string    `json:"no"`              // номер, как записан в сделке; у пропуска — первый номер
	To    string    `json:"to,omitempty"`    // пропуск из нескольких номеров подряд: No…To
	Deals []regDeal `json:"deals,omitempty"` // пусто — номер не найден; больше одной — номер повторяется
	Loose []string  `json:"loose,omitempty"` // файлы договоров «без студента», в имени которых этот номер
}

// номер договора в имени файла: «597 - ДОГОВОР № 597 - …», «Договор №597», «dogovor 597».
// Просто цифры в имени (даты, время) не берём: «WhatsApp Image 2026-12-11» не договор №11.
var reFileContractNo = regexp.MustCompile(`(?i)(?:^\s*|№\s*|#\s*|договор\D{0,4}|dogovor\D{0,4})(\d{1,5})(?:\D|$)`)

// GET /api/deals/register — реестр договоров (директор, администратор).
func hContractRegister(w http.ResponseWriter, r *http.Request, u *User) {
	all, err := loadDeals("")
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	// где лежит файл договора
	withDoc := map[int64]bool{} // студенты, у которых в документах есть договор
	if rows, err := db.Query(`SELECT DISTINCT student_id FROM docs WHERE slot='contract' AND student_id>0`); err == nil {
		for rows.Next() {
			var id int64
			rows.Scan(&id)
			withDoc[id] = true
		}
		rows.Close()
	}
	byClient := map[int64]bool{} // сделки, к которым продажник прикрепил договор в «Моих клиентах»
	if rows, err := db.Query(`SELECT DISTINCT c.deal_id FROM sales_clients c JOIN attachments a ON a.owner_kind='clcontract' AND a.owner_id=c.id WHERE c.deal_id IS NOT NULL`); err == nil {
		for rows.Next() {
			var id int64
			rows.Scan(&id)
			byClient[id] = true
		}
		rows.Close()
	}
	made := map[int64]bool{} // договор составлен в программе («Договоры»)
	if rows, err := db.Query(`SELECT DISTINCT deal_id FROM contracts WHERE deal_id IS NOT NULL AND template<>'receipt'`); err == nil {
		for rows.Next() {
			var id int64
			rows.Scan(&id)
			made[id] = true
		}
		rows.Close()
	}
	loose := map[int][]string{} // номер → файлы договоров без студента
	if rows, err := db.Query(`SELECT orig_name, title FROM docs WHERE slot='contract' AND student_id=0 ORDER BY id`); err == nil {
		for rows.Next() {
			var name, title string
			rows.Scan(&name, &title)
			seen := map[int]bool{}
			for _, s := range []string{name, title} {
				for _, m := range reFileContractNo.FindAllStringSubmatch(s, -1) {
					if n, _ := strconv.Atoi(m[1]); n > 0 && !seen[n] && len(loose[n]) < 3 {
						seen[n] = true
						loose[n] = append(loose[n], name)
					}
				}
			}
		}
		rows.Close()
	}

	nums := map[int][]regDeal{}
	other := map[string][]regDeal{}   // номера не цифрами: «416/2», «А-12»
	otherLabel := map[string]string{} // как такой номер записан в первой сделке
	noNumber, noFile := 0, 0
	max := 0
	for _, d := range all {
		if contractKey(d.ContractNo) == "" {
			noNumber++
			continue
		}
		x := regDeal{ID: d.ID, Date: d.Date, Client: d.Client, Manager: d.Manager, Program: d.Program, Amount: d.Amount, Where: ModeMain}
		switch {
		case d.Terminated():
			x.Where = ModeRefunds
		case d.Archived():
			x.Where = ModeArchive
		}
		switch {
		case d.StudentID != nil && withDoc[*d.StudentID]:
			x.File = "student"
		case byClient[d.ID]:
			x.File = "client"
		case made[d.ID]:
			x.File = "made"
		default:
			noFile++
		}
		if n, err := strconv.Atoi(contractKey(d.ContractNo)); err == nil && n > 0 {
			nums[n] = append(nums[n], x)
			if n > max {
				max = n
			}
		} else {
			k := contractKey(d.ContractNo)
			if otherLabel[k] == "" {
				otherLabel[k] = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(d.ContractNo), "№#"))
			}
			other[k] = append(other[k], x)
		}
	}
	byDate := func(l []regDeal) {
		sort.Slice(l, func(i, j int) bool {
			if l[i].Date != l[j].Date {
				return l[i].Date < l[j].Date
			}
			return l[i].ID < l[j].ID
		})
	}

	rows := []regRow{}
	gaps, dups := 0, 0
	gapFrom := 0
	flush := func(to int) {
		if gapFrom == 0 {
			return
		}
		g := regRow{No: strconv.Itoa(gapFrom)}
		if to > gapFrom {
			g.To = strconv.Itoa(to)
		}
		rows = append(rows, g)
		gapFrom = 0
	}
	for n := 1; n <= max; n++ {
		l := nums[n]
		if len(l) == 0 {
			gaps++
			if len(loose[n]) == 0 {
				if gapFrom == 0 {
					gapFrom = n
				}
				continue
			}
		}
		flush(n - 1)
		if len(l) > 1 {
			dups++
		}
		byDate(l)
		row := regRow{No: strconv.Itoa(n), Deals: l}
		if len(l) == 0 || hasNoFile(l) {
			row.Loose = loose[n]
		}
		rows = append(rows, row)
	}
	flush(max)
	keys := make([]string, 0, len(other))
	for k := range other {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		l := other[k]
		byDate(l)
		if len(l) > 1 {
			dups++
		}
		rows = append(rows, regRow{No: otherLabel[k], Deals: l})
	}
	writeJSON(w, map[string]any{
		"rows": rows, "max": max, "numbers": len(nums) + len(other),
		"gaps": gaps, "dups": dups, "no_file": noFile, "no_number": noNumber,
	})
}

func hasNoFile(l []regDeal) bool {
	for _, x := range l {
		if x.File == "" {
			return true
		}
	}
	return false
}
