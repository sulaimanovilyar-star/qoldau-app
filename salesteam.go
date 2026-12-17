package main

// «Отдел продаж» у руководителя отдела продаж (роль rop).
//
// РОП работает как продажник (свои сделки, клиенты, зарплата), а здесь видит свой отдел только для чтения:
//   - по каждому продажнику за месяц: сделки, суммы, оплаты, долги, просрочки и его зарплату продаж;
//   - все сделки отдела с оплатами и графиком;
//   - клиентов продажников: черновики (нет договора или чека) и отправленных, с этапом.
// Отдел — тот, где карточка РОП в «Зарплата продаж → Сотрудники». Если отдел не указан — все отделы продаж и ЦЕНТР.
// Продажник без отдела (только что зарегистрировался) виден любому РОП, пока директор не поставит ему отдел.
// РОП может сменить продажника в сделке своего отдела и закрепить ничьи договоры (dealseller.go).
// Остальное в сделках и оплатах правит только директор. Карточки студентов и документы РОП не видит.

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"
)

type teamSeller struct {
	ID       int64          `json:"id"`
	Name     string         `json:"name"`
	Kind     string         `json:"kind"`
	Me       bool           `json:"me"`
	Deals    int            `json:"deals"`
	Amount   int64          `json:"amount"`
	Paid     int64          `json:"paid"`
	Left     int64          `json:"left"`
	Overdue  int            `json:"overdue"`  // сделок с просрочкой по графику
	Eligible int            `json:"eligible"` // сделок в бонусе
	Pay      map[string]any `json:"pay,omitempty"`
	Hidden   bool           `json:"hidden"` // РОП скрыл у себя (старый сотрудник)
	Gone     bool           `json:"gone"`   // ушёл (удалён): виден, пока у него есть сделки за выбранное время
}

type teamDeal struct {
	myDeal
	Seller   string `json:"seller"`
	SellerID int64  `json:"seller_id"`
	Hidden   bool   `json:"hidden"`
	Gone     bool   `json:"gone"`   // продажник ушёл: договор остаётся виден с пометкой
	Effect   string `json:"effect"` // что будет с зарплатой при смене продажника (payEffect)
}

type teamClient struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Seller      string `json:"seller"`
	Hidden      bool   `json:"hidden"`
	Deal        string `json:"deal"`
	Stage       string `json:"stage"`
	SentAt      string `json:"sent_at"`
	CreatedAt   string `json:"created_at"`
	HasContract bool   `json:"has_contract"`
	Receipts    int    `json:"receipts"`
	Archived    bool   `json:"archived"` // РОП убрал в архив (teamclients.go)
}

// teamOf: кого видит РОП — сотрудники его отдела (или всех отделов продаж, если отдел не указан).
func teamOf(sw *spWorld, me *SpStaff) []*SpStaff {
	out := []*SpStaff{}
	for _, s := range sw.staff {
		if s.ID != me.ID && sw.deptArchived(s.DeptID) { // отдел в архиве — не виден и РОП
			continue
		}
		switch {
		case s.ID == me.ID:
		case s.DeptID == nil:
			// без отдела (новый продажник, директор ещё не поставил отдел): виден, если это учётка продаж
			if s.UserID == nil || !salesRole(s.UserRole) {
				continue
			}
		case me.DeptID != nil:
			if *s.DeptID != *me.DeptID {
				continue
			}
		default:
			if dp := sw.depts[*s.DeptID]; dp == nil || (dp.Kind != "sales" && dp.Kind != "center") {
				continue
			}
		}
		out = append(out, s)
	}
	return out
}

// GET /api/team/sales?month=ГГГГ-ММ (или month=all — все месяцы сразу, без зарплаты)
func hTeamSales(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "rop" {
		fail(w, 403, "Раздел для руководителя отдела продаж")
		return
	}
	sw, me := spSeller(w, u)
	if sw == nil {
		return
	}
	month := r.URL.Query().Get("month")
	all := month == "all" // все договоры отдела за всё время; зарплата — только по месяцам
	if !all && !spMonthOK(month) {
		month = now().Format("2006-01")
	}
	today := todayS()
	team := teamOf(sw, me)
	var rows map[int64]*SpRow
	if !all {
		rows = sw.rows(month)
	}
	hidden := teamHidden(u.ID)
	sellers := map[int64]*teamSeller{}
	list := []*teamSeller{}
	for _, s := range team {
		// ушедший (удалённый) продажник остаётся, только если у него есть сделки за это время (см. ниже)
		gone := s.ArchivedFrom != "" && (all || s.ArchivedFrom <= month)
		t := &teamSeller{ID: s.ID, Name: s.Name, Kind: SpKindNames[s.Kind], Me: s.ID == me.ID, Hidden: hidden[s.ID] && s.ID != me.ID, Gone: gone}
		if row := rows[s.ID]; row != nil {
			t.Pay = sellerPay(row, month)
		}
		sellers[s.ID] = t
		list = append(list, t)
	}
	deals := []teamDeal{}
	for i := len(sw.deals) - 1; i >= 0; i-- {
		d := sw.deals[i]
		t := sellers[d.Seller]
		pm := payMonthOfDay(d.Date, sw.ov)
		if t == nil || (!all && pm != month) {
			continue
		}
		x := myDealOf(d, sw.byID[d.Seller], pm, today)
		deals = append(deals, teamDeal{myDeal: x, Seller: t.Name, SellerID: t.ID, Hidden: t.Hidden, Gone: t.Gone, Effect: payEffect(sw, pm)})
		t.Deals++
		if !d.Terminated() {
			t.Amount += d.Amount
			t.Paid += d.Paid()
			t.Left += d.Left()
		}
		if x.Overdue > 0 {
			t.Overdue++
		}
		if x.Eligible {
			t.Eligible++
		}
	}
	keep := list[:0]
	for _, t := range list {
		if t.Gone && t.Deals == 0 && t.Pay == nil {
			continue // ушёл и за это время ничего не продал — в списке не нужен
		}
		keep = append(keep, t)
	}
	list = keep
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Amount != list[j].Amount {
			return list[i].Amount > list[j].Amount
		}
		return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
	})
	// клиенты продажников отдела (у кого есть учётка)
	names := map[int64]string{}
	hid := map[int64]bool{}
	for _, s := range team {
		if s.UserID != nil {
			names[*s.UserID] = s.Name
			hid[*s.UserID] = hidden[s.ID] && s.ID != me.ID
		}
	}
	clients := []teamClient{}
	if rs, err := db.Query(`SELECT id,user_id FROM sales_clients ORDER BY sent_at<>'', id DESC`); err == nil {
		type ref struct{ id, uid int64 }
		var refs []ref
		for rs.Next() {
			var x ref
			rs.Scan(&x.id, &x.uid)
			if _, ok := names[x.uid]; ok {
				refs = append(refs, x)
			}
		}
		rs.Close()
		for _, x := range refs {
			c, _, err := loadSalesClient(x.id)
			if err != nil {
				continue
			}
			tc := teamClient{ID: c.ID, Name: c.Form.Name, Seller: names[x.uid], Hidden: hid[x.uid], Deal: c.Deal, Stage: c.Stage, SentAt: c.SentAt, CreatedAt: c.CreatedAt, Archived: c.Archived != ""}
			for _, f := range c.Files {
				if f.Type == "contract" {
					tc.HasContract = true
				} else {
					tc.Receipts++
				}
			}
			clients = append(clients, tc)
		}
	}
	dept := "Все отделы продаж"
	if me.DeptID != nil && sw.depts[*me.DeptID] != nil {
		dept = sw.depts[*me.DeptID].Name
	}
	if all {
		month = "all"
	}
	writeJSON(w, map[string]any{"month": month, "dept": dept, "sellers": list, "deals": deals, "clients": clients,
		"months": spMonthsList(sw), "status_names": PayStatusNames, "assignable": ropScope(sw, me).sellers()})
}

// teamHidden: кого РОП скрыл у себя в «Отделе продаж» (старые сотрудники). Только его список:
// в зарплате, у директора и у других ничего не меняется.
func teamHidden(uid int64) map[int64]bool {
	out := map[int64]bool{}
	var v string
	if db.QueryRow(`SELECT value FROM user_prefs WHERE user_id=? AND key='team_hidden'`, uid).Scan(&v) == nil {
		var ids []int64
		json.Unmarshal([]byte(v), &ids)
		for _, id := range ids {
			out[id] = true
		}
	}
	return out
}

// POST /api/team/hide {staff_id, hidden} — скрыть или вернуть сотрудника в своём «Отделе продаж».
func hTeamHide(w http.ResponseWriter, r *http.Request, u *User) {
	if u.Role != "rop" {
		fail(w, 403, "Раздел для руководителя отдела продаж")
		return
	}
	var in struct {
		StaffID int64 `json:"staff_id"`
		Hidden  bool  `json:"hidden"`
	}
	if readJSON(r, &in) != nil || in.StaffID == 0 {
		fail(w, 400, "Неверные данные")
		return
	}
	h := teamHidden(u.ID)
	if in.Hidden {
		h[in.StaffID] = true
	} else {
		delete(h, in.StaffID)
	}
	ids := []int64{}
	for id := range h {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	b, _ := json.Marshal(ids)
	db.Exec(`INSERT INTO user_prefs(user_id,key,value) VALUES(?,?,?) ON CONFLICT(user_id,key) DO UPDATE SET value=excluded.value`, u.ID, "team_hidden", string(b))
	writeJSON(w, map[string]any{"ok": true})
}
