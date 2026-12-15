package main

// «Продажи» → «Проверка» → «Без продажника»: договоры, которые программа не смогла закрепить за продажником.
// В сделке нет продажника, а имя менеджера в ней не совпадает ни с одной карточкой в «Зарплата продаж → Сотрудники»
// (например, «Айгерим С.» вместо полного имени — так бывает в сделках из Бугмашины).
// Такие договоры не попадают ни к продажнику, ни в отдел, и бонус по ним никому не начислен.
// Директор (или РОП — только за свой отдел, см. dealseller.go) выбирает продажника сразу для всех договоров
// с одинаковым именем в сделке; программа подсказывает похожих.
// РОП не видит ничьи договоры, имя в которых похоже на продажника другого отдела: их закрепляет директор.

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

// nsResult: ничьи договоры, которые видит этот пользователь.
type nsResult struct {
	groups []*nsGroup
	total  int
	ids    map[int64]struct{} // все договоры из списка: РОП закрепляет только их
}

// noSellerGroups: ничьи договоры по группам. Подсказки — только из тех, кого можно выбрать (sc).
// Для РОП группа, самый похожий продажник которой из другого отдела, не показывается.
func noSellerGroups(sc *sellerScope) nsResult {
	sw := sc.sw
	all := []nsSeller{} // все продажники (кроме учителей): с кем сравнивать имя в сделке
	cards := map[int64][]string{}
	for _, s := range sw.staff {
		if s.Kind == "teacher" {
			continue
		}
		all = append(all, nsSeller{ID: s.ID, Name: s.Name, Gone: s.ArchivedFrom != ""})
		cards[s.ID] = dealNameWords(s.Name)
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].Gone != all[j].Gone {
			return !all[i].Gone
		}
		return strings.ToLower(all[i].Name) < strings.ToLower(all[j].Name)
	})
	groups := map[string]*nsGroup{}
	order := []string{}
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
		g.Deals = append(g.Deals, nsDeal{ID: d.ID, Date: d.Date, Client: d.Client, No: d.ContractNo, Program: d.Program, Amount: d.Amount, PayMonth: pm, Effect: payEffect(sw, pm)})
		g.Amount += d.Amount
	}
	res := nsResult{groups: []*nsGroup{}, ids: map[int64]struct{}{}}
	for _, k := range order {
		g := groups[k]
		words := dealNameWords(g.Manager)
		type cand struct {
			id    int64
			score int
		}
		var cs []cand
		for _, s := range all {
			if score := nameScore(words, cards[s.ID]); score >= 3 {
				cs = append(cs, cand{s.ID, score})
			}
		}
		sort.SliceStable(cs, func(i, j int) bool { return cs[i].score > cs[j].score })
		if sc.rop && len(cs) > 0 && !sc.ids[cs[0].id] {
			continue // похоже на продажника другого отдела — закрепляет директор
		}
		g.Suggest = []int64{}
		for _, c := range cs {
			if len(g.Suggest) < 3 && sc.ids[c.id] {
				g.Suggest = append(g.Suggest, c.id)
			}
		}
		res.groups = append(res.groups, g)
		res.total += len(g.Deals)
		for _, x := range g.Deals {
			res.ids[x.ID] = struct{}{}
		}
	}
	sort.SliceStable(res.groups, func(i, j int) bool { return len(res.groups[i].Deals) > len(res.groups[j].Deals) })
	return res
}

// GET /api/deals/noseller — ничьи договоры по группам и кого можно выбрать (директор, админ, РОП — свой отдел).
func hDealsNoSeller(w http.ResponseWriter, r *http.Request, u *User) {
	sc := scopeFor(w, u)
	if sc == nil {
		return
	}
	res := noSellerGroups(sc)
	writeJSON(w, map[string]any{"groups": res.groups, "sellers": sc.sellers(), "total": res.total})
}

// POST /api/deals/assign-seller {ids, staff_id} — директор (или РОП за свой отдел) закрепляет ничьи договоры за продажником.
// Меняются только договоры, у которых продажника всё ещё нет; имя менеджера в сделке становится именем карточки.
// Сделка помечается изменённой здесь: повторный перенос из Бугмашины её не трогает.
func hDealsAssignSeller(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		IDs     []int64 `json:"ids"`
		StaffID int64   `json:"staff_id"`
	}
	if readJSON(r, &in) != nil || len(in.IDs) == 0 || len(in.IDs) > 5000 {
		fail(w, 400, "Отметь договоры")
		return
	}
	sc := scopeFor(w, u)
	if sc == nil {
		return
	}
	if m := sc.pick(in.StaffID); m != "" {
		fail(w, 400, m)
		return
	}
	name := sc.sw.byID[in.StaffID].Name
	var allowed map[int64]struct{}
	if sc.rop {
		allowed = noSellerGroups(sc).ids
	}
	labels := []string{}
	tx, err := db.Begin()
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer tx.Rollback()
	n := 0
	for _, id := range in.IDs {
		if _, ok := allowed[id]; sc.rop && !ok {
			continue // РОП: только ничьи договоры из его списка
		}
		res, err := tx.Exec(`UPDATE deals SET staff_id=?, manager=?, updated_at=?, edited=1 WHERE id=? AND (staff_id IS NULL OR staff_id NOT IN (SELECT id FROM sp_staff))`, in.StaffID, name, nowS(), id)
		if err != nil {
			fail(w, 500, err.Error())
			return
		}
		k, _ := res.RowsAffected()
		n += int(k)
		if d := sc.sw.dealByID[id]; k > 0 && d != nil && len(labels) < 10 {
			labels = append(labels, dealLabel(d.Deal))
		}
	}
	if err := tx.Commit(); err != nil {
		fail(w, 500, err.Error())
		return
	}
	more := ""
	if n > len(labels) {
		more = " и др."
	}
	auditDetail(r, "продажник «"+name+"» закреплён за договорами ("+itoa(n)+"): "+strings.Join(labels, "; ")+more)
	writeJSON(w, map[string]any{"ok": true, "n": n})
}
