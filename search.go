package main

// Поиск вверху программы: ФИО студента или клиента, № договора, телефон.
// Директор и админ: студенты (открывается карточка) и сделки с договорами (открывается окно сделки).
// РОП: только сделки своего отдела (ropScope в dealseller.go), студентов не ищет — их карточки он не видит.
// Казахские буквы ищутся как русские (Айгерім = Айгерим), регистр не важен, слова — в любом порядке.

import (
	"net/http"
	"sort"
	"strings"
)

type foundStudent struct {
	ID        int64    `json:"id"`
	Name      string   `json:"name"`
	Stage     int      `json:"stage"`
	Archived  bool     `json:"archived"`
	Contracts []string `json:"contracts"`
	rank      int
}

type foundDeal struct {
	ID        int64  `json:"id"`
	Client    string `json:"client"`
	No        string `json:"contract_no"`
	Student   string `json:"student"`
	StudentID *int64 `json:"student_id"`
	Date      string `json:"date"`
	Program   string `json:"program"`
	Amount    int64  `json:"amount"`
	Where     string `json:"where"`            // main | archive (4+6/6+6) | refunds
	Seller    string `json:"seller,omitempty"` // для РОП: чей договор
	rank      int
}

// searchFold: текст для поиска — строчные, казахские буквы как русские, точки и запятые как пробелы.
func searchFold(s string) string { return strings.Join(dealNameWords(s), " ") }

func onlyDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// GET /api/search?q=…
func hSearch(w http.ResponseWriter, r *http.Request, u *User) {
	var keep func(*Deal) (string, bool) // РОП: только сделки своего отдела; строка — продажник
	switch {
	case u.Role == "rop":
		sw, me := spSeller(w, u)
		if sw == nil {
			return
		}
		sc := ropScope(sw, me)
		keep = func(d *Deal) (string, bool) {
			x := sw.dealByID[d.ID]
			if x == nil || !sc.ids[x.Seller] {
				return "", false
			}
			return sw.byID[x.Seller].Name, true
		}
	case !fullRole(u.Role):
		fail(w, 403, "Поиск по всем студентам и договорам — у директора и администратора")
		return
	}
	raw := strings.TrimSpace(r.URL.Query().Get("q"))
	words := dealNameWords(raw)
	out := map[string]any{"students": []foundStudent{}, "deals": []foundDeal{}}
	if len([]rune(raw)) < 2 || len(words) == 0 {
		writeJSON(w, out)
		return
	}
	qNo := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(strings.TrimPrefix(raw, "№")), "#"))
	qDigits := onlyDigits(raw)
	phoneQ := len(qDigits) >= 5 && len(qDigits) >= len([]rune(strings.ReplaceAll(raw, " ", "")))-3 // похоже на телефон
	match := func(hay string) bool {
		h := searchFold(hay)
		for _, w := range words {
			if !strings.Contains(h, w) {
				return false
			}
		}
		return true
	}
	noRank := func(no string) int { // 0 — номер договора совпал целиком, 1 — начинается так же
		n := strings.ToLower(strings.TrimSpace(no))
		switch {
		case n == "" || qNo == "":
			return 9
		case n == qNo:
			return 0
		case strings.HasPrefix(n, qNo):
			return 1
		}
		return 9
	}

	names := studentNames()
	deals, err := loadDeals(`ORDER BY date DESC, id DESC`)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	byStudent := map[int64][]string{}
	fd := []foundDeal{}
	for _, d := range deals {
		seller := ""
		if keep != nil {
			s, ok := keep(d)
			if !ok {
				continue
			}
			seller = s
		}
		stu := ""
		if d.StudentID != nil {
			stu = names[*d.StudentID].name
			if d.ContractNo != "" {
				byStudent[*d.StudentID] = append(byStudent[*d.StudentID], d.ContractNo)
			}
		}
		rank := noRank(d.ContractNo)
		hit := rank < 9 || match(d.Client+" "+stu+" "+d.ContractNo)
		if !hit && phoneQ && strings.Contains(onlyDigits(d.Phone), qDigits) {
			hit, rank = true, 5
		}
		if !hit {
			continue
		}
		if rank == 9 {
			rank = 3
			if strings.HasPrefix(searchFold(d.Client), words[0]) || strings.HasPrefix(searchFold(stu), words[0]) {
				rank = 2
			}
		}
		where := "main"
		if d.Terminated() {
			where = "refunds"
		} else if d.Archived() {
			where = "archive"
		}
		fd = append(fd, foundDeal{ID: d.ID, Client: d.Client, No: d.ContractNo, Student: stu, StudentID: d.StudentID, Date: d.Date, Program: d.Program, Amount: d.Amount, Where: where, Seller: seller, rank: rank})
	}
	sort.SliceStable(fd, func(i, j int) bool { return fd[i].rank < fd[j].rank })

	fs := []foundStudent{}
	if keep != nil { // РОП: без студентов
		if len(fd) > 20 {
			fd = fd[:20]
		}
		writeJSON(w, map[string]any{"students": fs, "deals": fd})
		return
	}
	rows, err := db.Query(`SELECT id,name,phone,stage,archived FROM students ORDER BY archived, name`)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	for rows.Next() {
		var s foundStudent
		var phone string
		var a int
		rows.Scan(&s.ID, &s.Name, &phone, &s.Stage, &a)
		s.Archived = a == 1
		s.Contracts = byStudent[s.ID]
		if s.Contracts == nil {
			s.Contracts = []string{}
		}
		s.rank = 9
		for _, no := range s.Contracts {
			if r := noRank(no); r < s.rank {
				s.rank = r
			}
		}
		switch {
		case s.rank < 9:
		case match(s.Name):
			s.rank = 3
			if strings.HasPrefix(searchFold(s.Name), words[0]) {
				s.rank = 2
			}
		case phoneQ && strings.Contains(onlyDigits(phone), qDigits):
			s.rank = 5
		default:
			continue
		}
		fs = append(fs, s)
	}
	rows.Close()
	sort.SliceStable(fs, func(i, j int) bool { return fs[i].rank < fs[j].rank })
	if len(fs) > 20 {
		fs = fs[:20]
	}
	if len(fd) > 20 {
		fd = fd[:20]
	}
	writeJSON(w, map[string]any{"students": fs, "deals": fd})
}

// dealStudentName: ФИО студента, привязанного к сделке («» — не привязан).
func dealStudentName(d *Deal, names map[int64]stuRef) string {
	if d.StudentID == nil {
		return ""
	}
	return names[*d.StudentID].name
}

// containsWords: все слова запроса (уже searchFold) есть в тексте — в любом порядке.
func containsWords(hay, folded string) bool {
	h := searchFold(hay)
	for _, w := range strings.Fields(folded) {
		if !strings.Contains(h, w) {
			return false
		}
	}
	return true
}

// dealQuery: поиск сделки по номеру договора и телефону — для «Продаж» и строки «Из сделки» в «Договорах».
// «№416» и «#416» ищут договор 416; телефон можно набрать цифрами, с 8 или +7 в начале.
type dealQuery struct {
	no, digits string
	phone      bool
}

func newDealQuery(raw string) dealQuery {
	raw = strings.TrimSpace(raw)
	q := dealQuery{no: strings.ToLower(strings.TrimPrefix(strings.TrimSpace(strings.TrimPrefix(raw, "№")), "#")), digits: phoneKey(raw)}
	q.phone = len(q.digits) >= 5 && len(onlyDigits(raw)) >= len([]rune(strings.ReplaceAll(raw, " ", "")))-3 // похоже на телефон
	return q
}

// phoneKey: цифры телефона без кода страны: «8 701 …» и «+7 701 …» — один номер.
func phoneKey(s string) string {
	d := onlyDigits(s)
	if len(d) == 11 && (d[0] == '7' || d[0] == '8') {
		d = d[1:]
	}
	return d
}

// rank: 0 — номер договора совпал целиком, 1 — начинается так же, 5 — телефон, 9 — нет.
func (q dealQuery) rank(d *Deal) int {
	if n := strings.ToLower(strings.TrimSpace(d.ContractNo)); n != "" && q.no != "" {
		if n == q.no {
			return 0
		}
		if strings.HasPrefix(n, q.no) {
			return 1
		}
	}
	if q.phone && strings.Contains(phoneKey(d.Phone), q.digits) {
		return 5
	}
	return 9
}
