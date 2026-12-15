package main

// «Продажи» → «Проверка» → «Без продажника»: договоры, которые программа не смогла закрепить за продажником.
// В сделке нет продажника, а имя менеджера в ней не совпадает ни с одной карточкой в «Зарплата продаж → Сотрудники»
// (например, «Айгерим С.» вместо полного имени — так бывает в сделках из Бугмашины).
// Такие договоры не видят ни продажник, ни РОП, и бонус по ним никому не начислен.
// Директор выбирает продажника сразу для всех договоров с одинаковым именем в сделке; программа подсказывает похожих.

import (
	"net/http"
	"sort"
	"strings"
)

type nsDeal struct {
	ID       int64  `json:"id"`
	Date     string `json:"date"`
	Client   string `json:"client"`
	No       string `json:"contract_no"`
	Program  string `json:"program"`
	Amount   int64  `json:"amount"`
	PayMonth string `json:"month"`  // месяц зарплаты, к которому относится продажа
	Effect   string `json:"effect"` // bonus — бонус за этот месяц пересчитается; closed — месяц закрыт; manual — бонус тогда вносили вручную
}

type nsGroup struct {
	Manager string   `json:"manager"` // как записано в сделке («» — не указано)
	Deals   []nsDeal `json:"deals"`
	Amount  int64    `json:"amount"`
	Suggest []int64  `json:"suggest"` // похожие продажники, самый похожий первым
}

type nsSeller struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Gone bool   `json:"gone"`
}

// dealNameWords: слова имени для сравнения (nameWords из bmusers.go), точки и запятые — как пробелы («Айгерим С.»).
func dealNameWords(s string) []string {
	return nameWords(strings.NewReplacer(".", " ", ",", " ").Replace(s))
}

// nameScore: насколько имя в сделке похоже на имя карточки. Слово целиком — 3, начало длинного слова — 2,
// инициал («С» к «Серікова») — 1. Каждое слово карточки засчитывается один раз.
func nameScore(deal, card []string) int {
	used := make([]bool, len(card))
	score := 0
	for _, a := range deal {
		ra := len([]rune(a))
		best, bs := -1, 0
		for j, b := range card {
			if used[j] {
				continue
			}
			s := 0
			switch {
			case a == b && ra >= 2:
				s = 3
			case ra >= 4 && (strings.HasPrefix(b, a) || len([]rune(b)) >= 4 && strings.HasPrefix(a, b)):
				s = 2
			case ra <= 2 && strings.HasPrefix(b, a):
				s = 1
			}
			if s > bs {
				best, bs = j, s
			}
		}
		if best >= 0 {
			used[best] = true
			score += bs
		}
	}
	return score
}

// GET /api/deals/noseller — директор: ничьи договоры по группам и список продажников.
func hDealsNoSeller(w http.ResponseWriter, r *http.Request, u *User) {
	sw, err := loadSpWorld()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	sellers := []nsSeller{}
	cards := map[int64][]string{}
	for _, s := range sw.staff {
		if s.Kind == "teacher" {
			continue
		}
		sellers = append(sellers, nsSeller{ID: s.ID, Name: s.Name, Gone: s.ArchivedFrom != ""})
		cards[s.ID] = dealNameWords(s.Name)
	}
	sort.Slice(sellers, func(i, j int) bool {
		if sellers[i].Gone != sellers[j].Gone {
			return !sellers[i].Gone
		}
		return strings.ToLower(sellers[i].Name) < strings.ToLower(sellers[j].Name)
	})
	groups := map[string]*nsGroup{}
	order := []string{}
	total := 0
	for i := len(sw.deals) - 1; i >= 0; i-- {
		d := sw.deals[i]
		if d.Seller != 0 {
			continue
		}
		key := strings.Join(dealNameWords(d.Manager), " ")
		g := groups[key]
		if g == nil {
			g = &nsGroup{Manager: strings.TrimSpace(d.Manager)}
			groups[key] = g
			order = append(order, key)
		}
		pm := payMonthOfDay(d.Date, sw.ov)
		eff := "bonus"
		if _, ok := sw.closed[pm]; ok {
			eff = "closed"
		} else if pm < sw.autoFrom {
			eff = "manual"
		}
		g.Deals = append(g.Deals, nsDeal{ID: d.ID, Date: d.Date, Client: d.Client, No: d.ContractNo, Program: d.Program, Amount: d.Amount, PayMonth: pm, Effect: eff})
		g.Amount += d.Amount
		total++
	}
	list := []*nsGroup{}
	for _, k := range order {
		g := groups[k]
		words := dealNameWords(g.Manager)
		type cand struct {
			id    int64
			score int
		}
		var cs []cand
		for _, s := range sellers {
			if sc := nameScore(words, cards[s.ID]); sc >= 3 {
				cs = append(cs, cand{s.ID, sc})
			}
		}
		sort.SliceStable(cs, func(i, j int) bool { return cs[i].score > cs[j].score })
		g.Suggest = []int64{}
		for i, c := range cs {
			if i == 3 {
				break
			}
			g.Suggest = append(g.Suggest, c.id)
		}
		list = append(list, g)
	}
	sort.SliceStable(list, func(i, j int) bool { return len(list[i].Deals) > len(list[j].Deals) })
	writeJSON(w, map[string]any{"groups": list, "sellers": sellers, "total": total})
}

// POST /api/deals/assign-seller {ids, staff_id} — директор закрепляет ничьи договоры за продажником.
// Меняются только договоры, у которых продажника всё ещё нет; имя менеджера в сделке становится именем карточки.
func hDealsAssignSeller(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		IDs     []int64 `json:"ids"`
		StaffID int64   `json:"staff_id"`
	}
	if readJSON(r, &in) != nil || len(in.IDs) == 0 || len(in.IDs) > 5000 {
		fail(w, 400, "Отметь договоры")
		return
	}
	var name, kind string
	if db.QueryRow(`SELECT name,kind FROM sp_staff WHERE id=?`, in.StaffID).Scan(&name, &kind) != nil || kind == "teacher" {
		fail(w, 400, "Продажник не найден")
		return
	}
	tx, err := db.Begin()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer tx.Rollback()
	n := 0
	for _, id := range in.IDs {
		res, err := tx.Exec(`UPDATE deals SET staff_id=?, manager=?, updated_at=? WHERE id=? AND (staff_id IS NULL OR staff_id NOT IN (SELECT id FROM sp_staff))`, in.StaffID, name, nowS(), id)
		if err != nil {
			fail(w, 500, err.Error())
			return
		}
		k, _ := res.RowsAffected()
		n += int(k)
	}
	if err := tx.Commit(); err != nil {
		fail(w, 500, err.Error())
		return
	}
	auditDetail(r, "продажник «"+name+"» закреплён за договорами: "+itoa(n))
	writeJSON(w, map[string]any{"ok": true, "n": n})
}
