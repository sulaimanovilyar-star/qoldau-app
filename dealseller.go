package main

// Кто чей продажник в сделке: смена продажника и закрепление ничьих договоров.
//   - директор и админ — за любым продажником (кроме учителей);
//   - РОП — только за собой и продажниками своего отдела (teamOf в salesteam.go), и только договоры своего отдела
//     или ничьи, которые не похожи на продажника другого отдела. Суммы, оплаты и удаление РОП по-прежнему не трогает.
// Бонус переходит к новому продажнику со следующего пересчёта; закрытые месяцы зарплаты не меняются.
// Каждое изменение пишется в «Журнал»: какой договор, от кого к кому.

import (
	"net/http"
	"sort"
	"strings"
)

// sellerScope: за кем текущий пользователь может закреплять договоры.
type sellerScope struct {
	sw  *spWorld
	rop bool
	ids map[int64]bool
}

// scopeFor: nil — ответ с ошибкой уже отправлен.
func scopeFor(w http.ResponseWriter, u *User) *sellerScope {
	switch {
	case fullRole(u.Role):
		sw := spWorldOr500(w)
		if sw == nil {
			return nil
		}
		sc := &sellerScope{sw: sw, ids: map[int64]bool{}}
		for _, s := range sw.staff {
			if s.Kind != "teacher" {
				sc.ids[s.ID] = true
			}
		}
		return sc
	case u.Role == "rop":
		sw, me := spSeller(w, u)
		if sw == nil {
			return nil
		}
		return ropScope(sw, me)
	}
	fail(w, 403, "Менять продажника может директор или руководитель отдела продаж")
	return nil
}

// ropScope: РОП выбирает себя и продажников своего отдела.
func ropScope(sw *spWorld, me *SpStaff) *sellerScope {
	sc := &sellerScope{sw: sw, rop: true, ids: map[int64]bool{me.ID: true}}
	for _, s := range teamOf(sw, me) {
		if s.Kind != "teacher" {
			sc.ids[s.ID] = true
		}
	}
	return sc
}

// sellers: кого можно выбрать, работающие первыми.
func (sc *sellerScope) sellers() []nsSeller {
	out := []nsSeller{}
	for _, s := range sc.sw.staff {
		if sc.ids[s.ID] {
			out = append(out, nsSeller{ID: s.ID, Name: s.Name, Gone: s.ArchivedFrom != ""})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Gone != out[j].Gone {
			return !out[i].Gone
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

// pick: проверка выбранного продажника. «» — можно.
func (sc *sellerScope) pick(staff int64) string {
	if sc.ids[staff] {
		return ""
	}
	if s := sc.sw.byID[staff]; sc.rop && s != nil && s.Kind != "teacher" {
		return "Можно выбрать только себя или продажника своего отдела"
	}
	return "Продажник не найден"
}

// payEffect: что будет с зарплатой, если у продажи за этот месяц сменится продажник.
// bonus — бонус пересчитается; closed — месяц закрыт, зарплата не изменится; manual — бонус тогда вносили вручную.
func payEffect(sw *spWorld, pm string) string {
	if _, ok := sw.closed[pm]; ok {
		return "closed"
	}
	if pm < sw.autoFrom {
		return "manual"
	}
	return "bonus"
}

func staffName(sw *spWorld, id int64, fallback string) string {
	if s := sw.byID[id]; s != nil {
		return s.Name
	}
	if strings.TrimSpace(fallback) != "" {
		return strings.TrimSpace(fallback)
	}
	return "не указан"
}

// POST /api/deals/{id}/seller {staff_id} — сменить продажника в одной сделке (директор, админ, РОП).
func hDealSeller(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		StaffID int64 `json:"staff_id"`
	}
	if readJSON(r, &in) != nil || in.StaffID == 0 {
		fail(w, 400, "Выбери продажника")
		return
	}
	sc := scopeFor(w, u)
	if sc == nil {
		return
	}
	d := sc.sw.dealByID[pathID(r)]
	if d == nil {
		fail(w, 404, "Сделка не найдена")
		return
	}
	if sc.rop {
		mine := d.Seller != 0 && sc.ids[d.Seller]
		if d.Seller == 0 {
			_, mine = noSellerGroups(sc).ids[d.ID]
		}
		if !mine {
			fail(w, 403, "Это договор другого отдела: поменять продажника может директор")
			return
		}
	}
	if m := sc.pick(in.StaffID); m != "" {
		fail(w, 400, m)
		return
	}
	pm := payMonthOfDay(d.Date, sc.sw.ov)
	out := map[string]any{"ok": true, "month": pm, "effect": payEffect(sc.sw, pm)}
	cur, _ := dealStaffID(d.ID)
	if d.Seller == in.StaffID && cur == in.StaffID {
		out["same"] = true
		writeJSON(w, out)
		return
	}
	to := sc.sw.byID[in.StaffID].Name
	if _, err := db.Exec(`UPDATE deals SET staff_id=?, manager=?, updated_at=?, edited=1 WHERE id=?`, in.StaffID, to, nowS(), d.ID); err != nil {
		fail(w, 500, err.Error())
		return
	}
	auditDetail(r, dealLabel(d.Deal)+": продажник «"+staffName(sc.sw, d.Seller, d.Manager)+"» → «"+to+"»")
	writeJSON(w, out)
}

// dealStaffID: продажник, записанный в сделке (0 — не записан; d.Seller может быть найден по имени).
func dealStaffID(id int64) (int64, error) {
	var s *int64
	err := db.QueryRow(`SELECT staff_id FROM deals WHERE id=?`, id).Scan(&s)
	if s == nil {
		return 0, err
	}
	return *s, err
}
