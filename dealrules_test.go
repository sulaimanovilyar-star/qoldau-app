package main

import (
	"encoding/json"
	"reflect"
	"sort"
	"testing"
	"time"
)

// Тесты перенесены из Бугмашины (tests/*.test.ts): те же данные — те же ответы.

var tn int

func tdeal(f func(d *Deal)) *Deal {
	tn++
	d := &Deal{ID: int64(tn), Client: "K" + itoa(tn), Program: "1", Amount: 1_000_000, Date: "2026-03-05", Period: "2026-03"}
	if f != nil {
		f(d)
	}
	return d
}

func pays(a ...int64) []Payment {
	out := []Payment{}
	for _, x := range a {
		out = append(out, Payment{Date: "2026-03-05", Amount: x})
	}
	return out
}

func refs(date string, a int64) []Refund { return []Refund{{Date: date, Amount: a}} }

func eq[T any](t *testing.T, what string, got, want T) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: получили %v, ждали %v", what, got, want)
	}
}

func modeIDs(list []*Deal, mode, month string) []int64 {
	out := []int64{}
	for _, d := range list {
		if d.inMode(mode) && (month == "" || modeIgnoresMonth(mode) || d.Period == month) {
			out = append(out, d.ID)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// programs-46-66.test.ts
func TestProgramNames(t *testing.T) {
	for in, want := range map[string]string{
		"4 + 6": "4+6", "Программа 6+6": "6+6", "Программа 4 + 6": "4+6", "  PROGRAM   6 +6 ": "6+6",
		"Программа4+6": "4+6", "4+1": "4+1", "Программа 1": "1", "4 + 1": "", "": "", "Языковой курс": "", "бакалавриат": "Бакалавриат", " Бакалавриат ": "Бакалавриат",
	} {
		eq(t, "normalizeProgram("+in+")", normalizeProgram(in), want)
	}
	for in, want := range map[string]string{"6 + 6": "6+6", "6+6 Китай": "6+6", "Program 4 + 6": "4+6", "14+6": "", "4+61": "", "1": "", "4+1": ""} {
		eq(t, "archivedProgram("+in+")", archivedProgram(in), want)
	}
}

func TestArchiveModesAndMonths(t *testing.T) {
	a46old := tdeal(func(d *Deal) { d.Program, d.Date, d.Period = "4+6", "2025-01-10", "2025-01" })
	a66now := tdeal(func(d *Deal) { d.Program, d.Date, d.Period = "6+6", "2026-03-11", "2026-03" })
	mixNow := tdeal(func(d *Deal) { d.Program, d.Date, d.Period = "1", "2026-03-11", "2026-03" })
	mainOld := tdeal(func(d *Deal) { d.Program, d.Date, d.Period = "1", "2025-01-10", "2025-01" })
	list := []*Deal{a46old, a66now, mixNow, mainOld}
	// архив показывает все 4+6/6+6 за все месяцы
	eq(t, "archive", modeIDs(list, ModeArchive, "2026-03"), []int64{a46old.ID, a66now.ID})
	// активные скрывают архив и держат фильтр месяца
	eq(t, "main за март", modeIDs(list, ModeMain, "2026-03"), []int64{mixNow.ID})
	eq(t, "main все месяцы", modeIDs(list, ModeMain, ""), []int64{mixNow.ID, mainOld.ID})
	// «все» (контроль) показывает обе группы, месяц работает
	eq(t, "all за март", modeIDs(list, ModeAll, "2026-03"), []int64{a66now.ID, mixNow.ID})
}

// refund-archive.test.ts
func TestRefundTerminates(t *testing.T) {
	full := tdeal(func(d *Deal) { d.Payments = pays(1_000_000); d.Refunds = refs("2026-03-20", 1_000_000) })
	eq(t, "полный возврат: в активных нет", full.inMode(ModeMain), false)
	eq(t, "полный возврат: долг", full.Left(), int64(0))
	eq(t, "архив возвратов", totalsOf([]*Deal{full}), Totals{Count: 1, Clients: 1, Amount: 1_000_000, Paid: 0, Left: 0, Refunded: 1_000_000, Received: 1_000_000, Retained: 0})
	eq(t, "оплачено после возврата", full.Paid(), int64(0))

	adv := tdeal(func(d *Deal) { d.Payments = pays(400_000); d.Refunds = refs("2026-03-25", 400_000) })
	eq(t, "возврат аванса: долг", adv.Left(), int64(0))
	eq(t, "возврат аванса: продажи марта", monthFlow([]*Deal{adv}, "2026-03").Sold, int64(0))

	// поздний возврат в другом месяце: договор уходит из продаж, деньги марта остаются в марте
	late := tdeal(func(d *Deal) { d.Payments = pays(500_000); d.Refunds = refs("2026-05-10", 300_000) })
	eq(t, "март: продано", monthFlow([]*Deal{late}, "2026-03").Sold, int64(0))
	eq(t, "март: получено", monthFlow([]*Deal{late}, "2026-03").Received, int64(500_000))
	eq(t, "май: возвращено", monthFlow([]*Deal{late}, "2026-05").Refunded, int64(300_000))
	eq(t, "поздний: долг", late.Left(), int64(0))
	eq(t, "осталось у компании", totalsOf([]*Deal{late}).Retained, int64(200_000))

	// правила ничего не меняют в самих данных
	before, _ := json.Marshal(full)
	full.inMode(ModeMain)
	totalsOf([]*Deal{full})
	integrity([]*Deal{full})
	after, _ := json.Marshal(full)
	eq(t, "данные не меняются", string(after), string(before))
}

func TestPartialRefundKeepsContract(t *testing.T) {
	mk := func(res string) *Deal {
		return tdeal(func(d *Deal) { d.Resolution = res; d.Payments = pays(600_000); d.Refunds = refs("2026-03-20", 100_000) })
	}
	x := mk(RefPartial)
	eq(t, "состояние", x.RefundState(), RefPartial)
	eq(t, "в активных", x.inMode(ModeMain), true)
	eq(t, "в архиве возвратов", x.inMode(ModeRefunds), false)
	eq(t, "продано в марте", monthFlow([]*Deal{x}, "2026-03").Sold, int64(1_000_000))
	eq(t, "долг = договор − (получено − возвращено)", x.Left(), int64(500_000))
	if x.PayStatus() == PayRefund {
		t.Error("частичный возврат не должен давать статус «Возврат»")
	}
	y := mk("")
	eq(t, "без отметки — расторгнут", y.RefundState(), RefTerminated)
	eq(t, "без отметки — статус", y.PayStatus(), PayRefund)

	// refund-fixes.test.ts: 1 000 000 − (600 000 − 200 000) = 600 000
	z := tdeal(func(d *Deal) {
		d.Resolution = RefPartial
		d.Payments = pays(600_000)
		d.Refunds = refs("2026-05-01", 200_000)
	})
	eq(t, "долг частичного", z.Left(), int64(600_000))
	eq(t, "оплачено частичного", z.Paid(), int64(400_000))
	eq(t, "без возврата: долг", tdeal(func(d *Deal) { d.Payments = pays(300_000) }).Left(), int64(700_000))
	eq(t, "оплачено не меньше нуля", tdeal(func(d *Deal) { d.Payments = pays(100); d.Refunds = refs("2026-03-01", 500) }).Paid(), int64(0))
}

func TestArchivedRefundGoesToRefundArchive(t *testing.T) {
	x := tdeal(func(d *Deal) { d.Program = "4+6"; d.Payments = pays(1); d.Refunds = refs("2026-03-01", 1) })
	eq(t, "это 4+6", x.Archived(), true)
	eq(t, "в архиве возвратов", x.inMode(ModeRefunds), true)
	eq(t, "не в архиве 4+6/6+6", x.inMode(ModeArchive), false)
	eq(t, "не в активных", x.inMode(ModeMain), false)
}

func TestRefundFlags(t *testing.T) {
	eq(t, "возврат 1 ₸", len(tdeal(func(d *Deal) { d.Payments = pays(100); d.Refunds = refs("2026-03-01", 1) }).RefundFlags()) > 0, true)
	f := tdeal(func(d *Deal) { d.Payments = pays(100); d.Refunds = refs("2026-03-01", 500) }).RefundFlags()
	eq(t, "возврат больше оплат", f, []string{"возврат больше полученных оплат"})
	eq(t, "возврат без даты", tdeal(func(d *Deal) { d.Payments = pays(100); d.Refunds = refs("", 50) }).RefundFlags(), []string{"возврат без даты"})
	eq(t, "без возврата", len(tdeal(nil).RefundFlags()), 0)
}

func TestModesSeparate(t *testing.T) {
	plain := tdeal(nil)
	full := tdeal(func(d *Deal) { d.Payments = pays(1_000_000); d.Refunds = refs("2026-03-20", 1_000_000) })
	a66 := tdeal(func(d *Deal) { d.Program = "6+6" })
	list := []*Deal{plain, full, a66}
	eq(t, "main", modeIDs(list, ModeMain, ""), []int64{plain.ID})
	eq(t, "refunds", modeIDs(list, ModeRefunds, "2025-01"), []int64{full.ID})
	eq(t, "archive", modeIDs(list, ModeArchive, ""), []int64{a66.ID})
}

// client-status.ts: пороги статуса оплаты
func TestPayStatus(t *testing.T) {
	cases := []struct {
		amount, paid, ref int64
		want              string
	}{
		{1000, 0, 0, PayUnpaid}, {1000, 5, 0, PayUnpaid}, {1000, 6, 0, PayPrepaid}, {1000, 249, 0, PayPrepaid},
		{1000, 250, 0, PayPartial}, {1000, 749, 0, PayPartial}, {1000, 750, 0, PayAlmost}, {1000, 994, 0, PayAlmost},
		{1000, 995, 0, PayPaid}, {1000, 1004, 0, PayPaid}, {1000, 1006, 0, PayOver}, {1000, 500, 1, PayRefund},
		{0, 10, 0, PayPaid}, {0, 0, 0, PayUnpaid},
	}
	for _, c := range cases {
		eq(t, "payStatus", payStatus(c.amount, c.paid, c.ref), c.want)
	}
}

// legacy: старая запись Бугмашины без списка оплат
func TestLegacyPaid(t *testing.T) {
	d := tdeal(func(d *Deal) { d.LegacyPaid = 300_000 })
	eq(t, "старая оплата", d.Paid(), int64(300_000))
	d.Payments = pays(200_000)
	eq(t, "старая + новая оплата", d.Paid(), int64(500_000))
	eq(t, "долг", d.Left(), int64(500_000))
}

// balance-plan.test.ts
func TestBalancePlan(t *testing.T) {
	plan := []PlanItem{{ID: 1, Due: "2026-12-01", Amount: 300_000}, {ID: 2, Due: "2027-01-01", Amount: 300_000}}
	base := func(f func(d *Deal)) *Deal {
		return tdeal(func(d *Deal) {
			d.Payments = []Payment{{Date: "2026-11-01", Amount: 400_000}}
			d.Plan = plan
			if f != nil {
				f(d)
			}
		})
	}
	st := base(nil).planStatus("2026-11-15")
	eq(t, "пункты покрывают долг", []int64{st[0].Remaining, st[1].Remaining}, []int64{300_000, 300_000})
	eq(t, "всё в графике", base(nil).planUnscheduled(), int64(0))
	st = base(func(d *Deal) { d.Payments = append(d.Payments, Payment{Date: "2026-12-01", Amount: 300_000}) }).planStatus("2026-12-05")
	eq(t, "оплата закрывает ранний пункт", []int64{st[0].Remaining, st[1].Remaining}, []int64{0, 300_000})
	eq(t, "просрочка в днях", base(nil).planStatus("2026-12-11")[0].OverdueDays, 10)
	term := base(func(d *Deal) { d.Refunds = refs("2026-11-10", 100_000) })
	eq(t, "расторгнутый не ждёт оплат", len(upcoming([]*Deal{term}, "2026-11-15")), 0)
	eq(t, "долг без даты", base(func(d *Deal) { d.Plan = plan[:1] }).planUnscheduled(), int64(300_000))
}

// client-model.test.ts: один клиент — один номер
func TestAssignClientIDs(t *testing.T) {
	sales := []bmSale{{ID: "s1", Client: "Иванов Иван", Date: "2026-01-01"}, {ID: "s2", Client: "иванов  иван", Date: "2026-02-01"}, {ID: "s3", Client: "Петров", Date: "2026-01-05"}}
	m := assignClientIDs(sales)
	eq(t, "s1", m["s1"], "s1")
	eq(t, "s2", m["s2"], "s1")
	eq(t, "s3", m["s3"], "s3")
	renamed := []bmSale{{ID: "s1", Client: "Иванов Иван Иванович", ClientID: "s1", Date: "2026-01-01"}, {ID: "s2", Client: "Иванов Иван Иванович", ClientID: "s1", Date: "2026-02-01"}, {ID: "s9", Client: "Иванов Иван Иванович", Date: "2026-05-01"}}
	eq(t, "новая сделка того же клиента", assignClientIDs(renamed)["s9"], "s1")
}

// data-integrity.ts: только находит, ничего не исправляет
func TestIntegrity(t *testing.T) {
	over := tdeal(func(d *Deal) { d.Amount = 100; d.Payments = pays(200) })
	noDate := tdeal(func(d *Deal) { d.Payments = []Payment{{Amount: 10}} })
	a := tdeal(func(d *Deal) { d.ContractNo = "15"; d.Client = "А" })
	b := tdeal(func(d *Deal) { d.ContractNo = " 15 "; d.Client = "Б" })
	same := tdeal(func(d *Deal) { d.ContractNo = "16"; d.Client = "В" })
	same2 := tdeal(func(d *Deal) { d.ContractNo = "16"; d.Client = "в" })
	leg := tdeal(func(d *Deal) { d.LegacyPaid, d.LegacyGuess = 1_000_000, true })
	got := map[string][]int64{}
	for _, c := range integrity([]*Deal{over, noDate, a, b, same, same2, leg}) {
		for _, it := range c.Items {
			got[c.Key] = append(got[c.Key], it.DealID)
		}
	}
	eq(t, "переплата", got["overpaid"], []int64{over.ID})
	eq(t, "оплата без даты", got["noPayDate"], []int64{noDate.ID})
	eq(t, "один № у разных клиентов", got["dupContracts"], []int64{a.ID, b.ID})
	eq(t, "старая запись", got["legacy"], []int64{leg.ID})
}

func TestFmtMoney(t *testing.T) {
	eq(t, "1", fmtMoney(1_234_567), "1 234 567 ₸")
	eq(t, "2", fmtMoney(-500), "-500 ₸")
	eq(t, "3", fmtMoney(0), "0 ₸")
}

// дата с поясом из выгрузки: день по местному времени
func TestDayOfTimezone(t *testing.T) {
	in := time.Date(2026, 3, 4, 23, 30, 0, 0, time.Local).UTC().Format(time.RFC3339)
	eq(t, "UTC → местный день", dayOf(jstr(in)), "2026-03-04")
	eq(t, "простая дата", dayOf("2026-03-05"), "2026-03-05")
	eq(t, "через точки", dayOf("05.03.2026"), "2026-03-05")
	eq(t, "мусор", dayOf("завтра"), "")
}
