package main

// «Сводка» директора: главные цифры всех отчётов за месяц одним запросом.
// Цифры считают те же обработчики, что и разделы (Продажи, Расходы, Зарплата…), поэтому они совпадают
// с разделами. Один запрос — одна запись в журнале вместо шести «смотрел…».

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
)

// memWriter: ответ обработчика в память (обработчик вызывается внутри сервера, без сети).
type memWriter struct {
	h    http.Header
	code int
	buf  bytes.Buffer
}

func (m *memWriter) Header() http.Header {
	if m.h == nil {
		m.h = http.Header{}
	}
	return m.h
}
func (m *memWriter) Write(b []byte) (int, error) {
	if m.code == 0 {
		m.code = 200
	}
	return m.buf.Write(b)
}
func (m *memWriter) WriteHeader(c int) {
	if m.code == 0 {
		m.code = c
	}
}

// innerJSON вызывает обработчик раздела с теми же правами и разбирает его ответ в out.
func innerJSON(r *http.Request, u *User, h func(http.ResponseWriter, *http.Request, *User), path string, q url.Values, out any) bool {
	req, err := http.NewRequestWithContext(r.Context(), "GET", path+"?"+q.Encode(), nil)
	if err != nil {
		return false
	}
	req.RemoteAddr = r.RemoteAddr
	mw := &memWriter{}
	h(mw, req, u)
	return (mw.code == 0 || mw.code == 200) && json.Unmarshal(mw.buf.Bytes(), out) == nil
}

// GET /api/summary/reports?month=ГГГГ-ММ (директор и администратор)
func hSummaryReports(w http.ResponseWriter, r *http.Request, u *User) {
	month := r.URL.Query().Get("month")
	if !validDay(month + "-01") {
		month = now().Format("2006-01")
	}
	out := map[string]any{"month": month}

	var sales struct {
		Totals json.RawMessage `json:"totals"`
		Flow   json.RawMessage `json:"flow"`
	}
	if innerJSON(r, u, hDeals, "/api/deals", url.Values{"mode": {ModeMain}, "month": {month}}, &sales) {
		out["sales"] = sales
	}
	var exp struct {
		Total     int64           `json:"total"`
		PrevTotal *int64          `json:"prev_total"`
		Cash      json.RawMessage `json:"cash"`
	}
	if innerJSON(r, u, hExpenses, "/api/expenses", url.Values{"mode": {"month"}, "month": {month}}, &exp) {
		out["expenses"] = exp
	}
	var pay struct {
		Totals json.RawMessage `json:"totals"`
		Window json.RawMessage `json:"window"`
	}
	if innerJSON(r, u, hPayroll, "/api/payroll", url.Values{"month": {month}}, &pay) {
		out["payroll"] = pay
	}
	var sp struct {
		Totals json.RawMessage `json:"totals"`
		Rows   []any           `json:"rows"`
	}
	if innerJSON(r, u, hSalesPay, "/api/salespay", url.Values{"month": {month}}, &sp) {
		out["salespay"] = map[string]any{"totals": sp.Totals, "people": len(sp.Rows)}
	}
	var adv struct {
		Tiles json.RawMessage `json:"tiles"`
	}
	if innerJSON(r, u, hAdvances, "/api/advances", url.Values{}, &adv) {
		out["advances"] = adv
	}
	var adm struct {
		KPI json.RawMessage `json:"kpi"`
	}
	if innerJSON(r, u, hAdmissions, "/api/admissions", url.Values{}, &adm) {
		out["admissions"] = adm
	}
	var teach struct {
		Tiles json.RawMessage `json:"tiles"`
	}
	if innerJSON(r, u, hTeaching, "/api/teaching", url.Values{"period": {month}}, &teach) {
		out["teaching"] = teach
	}
	var open int
	db.QueryRow(`SELECT COUNT(*) FROM tasks WHERE status IN ('todo','accepted','in_progress')`).Scan(&open)
	out["tasks"] = map[string]int{"open": open, "overdue": taskCounts(u).AllOverdue}
	auditDetail(r, monthName(month)) // после разделов: они пишут свои подробности в тот же журнал
	writeJSON(w, out)
}
