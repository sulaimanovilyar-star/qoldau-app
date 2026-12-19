package main

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Журнал действий: кто, когда, с какого компьютера что открыл, изменил или удалил.
// Пишется автоматически для каждого запроса, который меняет данные, и для просмотра
// карточек, документов, зарплат и списка сотрудников. Удалить записи из программы нельзя.

var auditNames = map[string]string{
	"POST /api/password":                        "Сменил свой пароль",
	"POST /api/payroll/pay":                     "Отметил выплату зарплаты",
	"DELETE /api/payroll/pay/{id}":              "Удалил отметку о выплате зарплаты",
	"GET /api/me/pay":                           "Смотрел свою зарплату",
	"POST /api/login-name":                      "Сменил свой логин",
	"POST /api/students":                        "Добавил студента",
	"GET /api/students/{id}":                    "Открыл карточку студента",
	"PATCH /api/students/{id}":                  "Изменил данные студента",
	"POST /api/students/{id}/check":             "Отметил пункт чек-листа",
	"POST /api/students/{id}/sub":               "Перенёс студента в другую колонку",
	"POST /api/students/{id}/done":              "Нажал «Готово» (передал дальше)",
	"POST /api/students/{id}/return":            "Запросил возврат студента",
	"POST /api/students/{id}/refund":            "Отправил студента юристу (отказ, возврат денег)",
	"POST /api/refunds/{id}/take":               "Юрист взял возврат денег",
	"POST /api/refunds/{id}/close":              "Закрыл возврат денег",
	"POST /api/students/{id}/graduate":          "Отметил окончание учёбы",
	"POST /api/students/{id}/comments":          "Написал комментарий",
	"POST /api/students/{id}/docs":              "Загрузил документ",
	"GET /api/docs/{id}":                        "Открыл документ",
	"POST /api/returns/{id}/{act}":              "Ответил на запрос возврата",
	"POST /api/groups":                          "Создал группу вылета",
	"PATCH /api/groups/{id}":                    "Изменил группу вылета",
	"DELETE /api/groups/{id}":                   "Удалил группу вылета",
	"POST /api/time/{act}":                      "Учёт времени",
	"POST /api/students/{id}/move":              "Перенёс студента (директор)",
	"DELETE /api/students/{id}":                 "Удалил студента",
	"GET /api/users":                            "Смотрел список сотрудников",
	"POST /api/users":                           "Создал учётку сотрудника",
	"PATCH /api/users/{id}":                     "Изменил учётку сотрудника",
	"DELETE /api/users/{id}":                    "Удалил учётку",
	"POST /api/me/profile":                      "Изменил почту или телефон в профиле",
	"POST /api/me/photo":                        "Поставил фото в профиле",
	"DELETE /api/me/photo":                      "Убрал фото из профиля",
	"POST /api/users/{id}/photo":                "Поставил фото сотруднику",
	"DELETE /api/users/{id}/photo":              "Убрал фото сотрудника",
	"POST /api/ny/photo":                        "Поставил фото в новогоднее поздравление",
	"DELETE /api/ny/photo":                      "Убрал фото из новогоднего поздравления",
	"POST /api/me/gpt-chat":                     "Начал свой чат ChatGPT",
	"DELETE /api/users/{id}/gpt-chat":           "Дал сотруднику новый чат ChatGPT",
	"GET /api/payroll":                          "Смотрел зарплаты и премии",
	"GET /api/summary/reports":                  "Смотрел сводку отчётов (продажи, деньги, зарплата)",
	"POST /api/violations/{id}/excuse":          "Простил / вернул нарушение",
	"POST /api/settings":                        "Изменил настройки",
	"POST /api/backup":                          "Сделал резервную копию",
	"POST /api/update/check":                    "Проверил обновления",
	"POST /api/update/apply":                    "Запустил обновление программы",
	"POST /api/update/settings":                 "Изменил настройки обновления",
	"POST /api/canary/start":                    "Запустил новую версию у себя",
	"POST /api/canary/stop":                     "Вернул прежнюю версию",
	"POST /api/canary/promote":                  "Обновил программу у всех",
	"POST /api/teachnet":                        "Изменил вход из дома: включил, выключил или ссылку",
	"POST /api/teachnet/access":                 "Изменил, кому можно входить из дома",
	"GET /api/audit":                            "Смотрел журнал действий",
	"GET /api/weblog":                           "Смотрел журнал сайтов",
	"POST /api/partners":                        "Добавил вуз-партнёр",
	"PATCH /api/partners/{id}":                  "Изменил вуз-партнёр",
	"DELETE /api/partners/{id}":                 "Удалил вуз-партнёр",
	"POST /api/partners/{id}/media":             "Добавил фото или видео вуза",
	"DELETE /api/partners/{id}/media/{mid}":     "Убрал фото или видео вуза",
	"POST /api/import/preview":                  "Загрузил Excel для импорта",
	"POST /api/import/commit":                   "Импортировал студентов из Excel",
	"GET /api/security/key":                     "Смотрел ключ шифрования",
	"GET /api/deals":                            "Смотрел продажи",
	"POST /api/deals":                           "Добавил сделку",
	"GET /api/deals/{id}":                       "Открыл сделку",
	"PATCH /api/deals/{id}":                     "Изменил сделку",
	"DELETE /api/deals/{id}":                    "Удалил сделку",
	"POST /api/deals/{id}/items":                "Добавил оплату, возврат или пункт графика",
	"DELETE /api/deals/{id}/items/{kind}/{iid}": "Удалил оплату, возврат или пункт графика",
	"POST /api/deals/{id}/link":                 "Связал сделку со студентом",
	"POST /api/deals/{id}/seller":               "Сменил продажника в сделке",
	"POST /api/team/clients/{id}/archive":       "РОП: клиент продажника — в архив или из архива",
	"DELETE /api/team/clients/{id}":             "РОП удалил черновик клиента продажника",
	"POST /api/leads":                           "Добавил лид",
	"POST /api/leads/give":                      "Отдал лиды продажнику",
	"POST /api/leads/mode":                      "Изменил раздачу лидов",
	"POST /api/leads/dept":                      "Отдел продаж: название и состав",
	"POST /api/leads/dept/{id}/delete":          "Удалил отдел продаж",
	"POST /api/leads/idle":                      "Изменил время «Без звонка»",
	"POST /api/leads/{id}/status":               "Сменил статус лида",
	"PATCH /api/leads/{id}":                     "Изменил лид",
	"DELETE /api/leads/{id}":                    "Удалил лид",
	"POST /api/my/leads/{id}/open":              "Продажник открыл лид",
	"POST /api/my/leads/{id}/status":            "Продажник сменил статус лида",
	"PATCH /api/my/leads/{id}":                  "Продажник записал имя клиента",
	"POST /api/my/calls":                        "Записан звонок продажника",
	"POST /api/my/calls/{id}/match":             "Запись звонка привязана к чату",
	"DELETE /api/calls/{id}":                    "Удалил запись разговора",
	"POST /api/calls/settings":                  "Изменил запись звонков",
	"POST /api/deals/assign-seller":             "Закрепил договоры за продажником",
	"GET /api/expenses":                         "Смотрел расходы",
	"POST /api/expenses":                        "Добавил расход",
	"POST /api/expenses/import":                 "Перенёс расходы из Бугмашины",
	"PATCH /api/expenses/{id}":                  "Изменил расход",
	"DELETE /api/expenses/{id}":                 "Удалил расход",
	"POST /api/finance/moves":                   "Записал остаток или перевод между счетами",
	"DELETE /api/finance/moves/{id}":            "Удалил остаток или перевод между счетами",
	"GET /api/admissions":                       "Смотрел поступление",
	"POST /api/admissions/import":               "Перенёс поступление из Бугмашины",
	"POST /api/advance":                         "Попросил аванс",
	"POST /api/advance/{id}/cancel":             "Отменил заявку на аванс",
	"GET /api/advances":                         "Смотрел заявки на аванс",
	"POST /api/advances/import":                 "Перенёс авансы из Бугмашины",
	"POST /api/advances/{id}/decide":            "Решил по заявке на аванс",
	"POST /api/users/{id}/advance-block":        "Закрыл или открыл аванс сотруднику",
	"POST /api/contracts":                       "Сохранил договор",
	"GET /api/contracts/{id}/docx":              "Скачал договор",
	"DELETE /api/contracts/{id}":                "Удалил договор из истории",
	"POST /api/deals/import":                    "Переносил сделки из Бугмашины",
	"GET /api/doclib":                           "Смотрел библиотеку документов",
	"GET /api/doclib/packs":                     "Смотрел пакеты документов",
	"GET /api/doclib/log":                       "Смотрел журнал документов",
	"GET /api/doclib/{id}":                      "Открыл карточку документа",
	"POST /api/doclib/{id}/status":              "Изменил статус документа",
	"POST /api/doclib/{id}/dates":               "Изменил сроки документа",
	"POST /api/doclib/{id}/note":                "Написал комментарий к документу",
	"POST /api/doclib/{id}/move":                "Переложил документ (студент, тип, название)",
	"DELETE /api/doclib/{id}":                   "Удалил документ",
	"POST /api/doclib/import":                   "Переносил документы из Бугмашины",
	"GET /api/students/{id}/docs.zip":           "Скачал все документы студента (ZIP)",
	"POST /api/teaching/students":               "Добавил ученика (обучение)",
	"GET /api/teaching/students/{id}":           "Открыл карточку ученика (обучение)",
	"GET /api/teaching/students/{id}/dossier":   "Сформировал досье ученика для печати",
	"PATCH /api/teaching/students/{id}":         "Изменил ученика (обучение)",
	"DELETE /api/teaching/students/{id}":        "Удалил ученика (обучение)",
	"POST /api/teaching/students/{id}/reports":  "Написал отчёт по ученику",
	"DELETE /api/teaching/reports/{id}":         "Удалил отчёт по ученику",
	"POST /api/teaching/marks":                  "Отметил урок",
	"POST /api/teaching/marks/clear":            "Снял отметку урока",
	"POST /api/teaching/marks/bulk":             "Отметил уроки сразу у нескольких учеников",
	"POST /api/teaching/archive":                "Перенёс учеников в архив или вернул (обучение)",
	"POST /api/teaching/assign":                 "Назначил учителя ученикам",
	"POST /api/teaching/groups":                 "Создал учебную группу",
	"GET /api/teaching/groups/{id}":             "Открыл учебную группу",
	"GET /api/teaching/journal":                 "Открыл журнал учителя",
	"PATCH /api/teaching/groups/{id}":           "Изменил учебную группу",
	"DELETE /api/teaching/groups/{id}":          "Удалил учебную группу",
	"GET /api/teaching/credits":                 "Смотрел уроки-кредиты учителей",
	"POST /api/teaching/rate":                   "Изменил ставку учителя за урок",
	"GET /api/teaching/export":                  "Скачал список учеников (обучение)",
	"POST /api/teaching/import":                 "Переносил обучение из Бугмашины",
	"POST /api/tasks":                           "Поставил задачу",
	"PATCH /api/tasks/{id}":                     "Изменил задачу",
	"POST /api/tasks/{id}/status":               "Изменил статус задачи",
	"POST /api/tasks/{id}/ack":                  "Подтвердил получение задачи",
	"POST /api/tasks/{id}/cancel":               "Отменил задачу",
	"POST /api/tasks/{id}/reopen":               "Вернул задачу в работу",
	"POST /api/feed":                            "Написал в ленту",
	"DELETE /api/feed/{id}":                     "Удалил запись в ленте",
	"POST /api/feed/{id}/comments":              "Прокомментировал запись в ленте",
	"POST /api/feed/{id}/ack":                   "Ознакомился с объявлением",
	"POST /api/feed/{id}/pin":                   "Закрепил или открепил объявление",
	"DELETE /api/feed/comments/{id}":            "Удалил комментарий в ленте",
	"POST /api/chats/all":                       "Написал в общий чат",
	"POST /api/chats/dm/{id}":                   "Написал личное сообщение",
	"GET /api/chats/pair":                       "Смотрел переписку сотрудников",
	"DELETE /api/messages/{id}":                 "Удалил сообщение",
	"DELETE /api/chats/dm/{id}":                 "Удалил свою переписку с сотрудником",
	"DELETE /api/chats/pair":                    "Удалил переписку сотрудников",
	"POST /api/attachments":                     "Прикрепил файл к сообщению или записи",
	"GET /api/attachments/{id}":                 "Открыл файл (сообщения, лента или вуз)",
	"POST /api/comms/import":                    "Перенёс задачи, ленту и сообщения из Бугмашины",
	"GET /api/salespay":                         "Смотрел зарплату продажников",
	"GET /api/salespay/report":                  "Смотрел отчёт по зарплате продажников",
	"GET /api/salespay/journal":                 "Смотрел журнал бонусов продажников",
	"GET /api/salespay/recheck":                 "Сверял закрытый месяц зарплаты продаж",
	"GET /api/salespay/staff":                   "Смотрел сотрудников продаж",
	"POST /api/salespay/staff":                  "Добавил сотрудника продаж",
	"PATCH /api/salespay/staff/{id}":            "Изменил сотрудника продаж (оклад, правило бонуса)",
	"POST /api/salespay/depts":                  "Добавил отдел продаж",
	"PATCH /api/salespay/depts/{id}":            "Изменил отдел продаж",
	"POST /api/salespay/settings":               "Изменил настройки зарплаты продаж",
	"POST /api/salespay/deal-seller":            "Указал продажника в сделке",
	"POST /api/salespay/week-pay":               "Отметил выплату недельного бонуса",
	"POST /api/salespay/pay":                    "Провёл выплату продажнику (бонус, оклад, доплата)",
	"POST /api/salespay/items":                  "Добавил запись в ведомость продаж",
	"DELETE /api/salespay/items/{id}":           "Удалил запись из ведомости продаж",
	"POST /api/salespay/entry":                  "Изменил статус ведомости продаж",
	"POST /api/salespay/weeks":                  "Отнёс неделю к другому месяцу",
	"POST /api/salespay/close":                  "Закрыл или открыл месяц зарплаты продаж",
	"POST /api/salespay/import":                 "Переносил зарплату продажников из Бугмашины",
	"GET /api/my/sales":                         "Смотрел свои продажи",
	"POST /api/my/deals":                        "Продажник добавил сделку",
	"POST /api/my/deals/{id}/items":             "Продажник внёс оплату или пункт графика",
}

// auditKey: обработчик может сам дописать подробность в журнал (auditDetail),
// когда нужное (имя ученика, дата урока) приходит в теле запроса, а не в адресе.
type auditKey struct{}

func auditDetail(r *http.Request, s string) {
	if p, ok := r.Context().Value(auditKey{}).(*string); ok {
		*p = trunc(s, 300)
	}
}

var timeActs = map[string]string{"in": "Отметил приход", "out": "Отметил уход", "away": "Отошёл", "back": "Вернулся"}

type statusRec struct {
	http.ResponseWriter
	code int
}

func (s *statusRec) WriteHeader(c int) {
	if s.code == 0 {
		s.code = c
	}
	s.ResponseWriter.WriteHeader(c)
}
func (s *statusRec) Write(b []byte) (int, error) {
	if s.code == 0 {
		s.code = 200
	}
	return s.ResponseWriter.Write(b)
}

// Нужен для http.ServeContent (видео с перемоткой) и потоковой отдачи.
func (s *statusRec) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func auditable(r *http.Request) (string, bool) {
	name, ok := auditNames[r.Pattern]
	if !ok {
		return "", false
	}
	if r.Pattern == "POST /api/time/{act}" {
		act := r.PathValue("act")
		t, ok := timeActs[act]
		return t, ok // ping не пишем: это просто «я на месте» раз в минуту
	}
	// Видео и PDF подгружаются кусками: пишем только первый запрос
	if r.Method == "GET" && r.Header.Get("Range") != "" && !strings.HasPrefix(r.Header.Get("Range"), "bytes=0-") {
		return "", false
	}
	return name, true
}

func auditWrap(f func(http.ResponseWriter, *http.Request, *User)) func(http.ResponseWriter, *http.Request, *User) {
	return func(w http.ResponseWriter, r *http.Request, u *User) {
		action, ok := auditable(r)
		if !ok {
			f(w, r, u)
			return
		}
		rec := &statusRec{ResponseWriter: w}
		started := nowS()
		own := new(string)
		r = r.WithContext(context.WithValue(r.Context(), auditKey{}, own))
		// сделку читаем до обработчика: после удаления её уже не найти
		dealDetail, dealStudent := "", (*int64)(nil)
		if strings.Contains(r.Pattern, "/api/deals/{id}") {
			var c, no string
			if db.QueryRow(`SELECT client,contract_no,student_id FROM deals WHERE id=?`, pathID(r)).Scan(&c, &no, &dealStudent) == nil {
				dealDetail = c
				if no != "" {
					dealDetail += " · №" + no
				}
			}
		}
		if strings.Contains(r.Pattern, "/api/advances/{id}") || strings.Contains(r.Pattern, "/api/advance/{id}") {
			var n string
			var a int64
			if db.QueryRow(`SELECT COALESCE(u.name,x.emp_name),x.amount FROM advances x LEFT JOIN users u ON u.id=x.user_id WHERE x.id=?`, pathID(r)).Scan(&n, &a) == nil {
				dealDetail = n + " · " + fmtMoney(a)
			}
		}
		if strings.Contains(r.Pattern, "/api/contracts/{id}") {
			var c, no string
			if db.QueryRow(`SELECT client,number FROM contracts WHERE id=?`, pathID(r)).Scan(&c, &no) == nil {
				dealDetail = c + " · №" + no
			}
		}
		if strings.Contains(r.Pattern, "/api/expenses/{id}") {
			var c string
			var a int64
			if db.QueryRow(`SELECT category,amount FROM expenses WHERE id=?`, pathID(r)).Scan(&c, &a) == nil {
				dealDetail = c + " · " + fmtMoney(a) // для расхода sid не нужен: он не про студента
			}
		}
		if strings.Contains(r.Pattern, "/api/doclib/{id}") { // документ библиотеки: до обработчика, после удаления его не найти
			var s int64
			var slot, orig string
			if db.QueryRow(`SELECT student_id,slot,orig_name FROM docs WHERE id=?`, pathID(r)).Scan(&s, &slot, &orig) == nil {
				dealDetail = slotTitle(slot) + " (" + orig + ")"
				if s != 0 {
					dealStudent = &s
				}
			}
		}
		if strings.Contains(r.Pattern, "/api/teaching/") {
			dealDetail = teachAuditName(r) // имя ученика или группы читаем до удаления
		}
		if strings.HasPrefix(r.Pattern, "POST /api/tasks/{id}") || r.Pattern == "PATCH /api/tasks/{id}" {
			// задача: название и студент (tasks.go)
			if db.QueryRow(`SELECT title,student_id FROM tasks WHERE id=?`, pathID(r)).Scan(&dealDetail, &dealStudent) == nil {
				dealDetail = "«" + trunc(dealDetail, 100) + "»"
			}
		}
		if r.Pattern == "POST /api/chats/dm/{id}" || r.Pattern == "GET /api/chats/pair" || r.Pattern == "DELETE /api/chats/dm/{id}" || r.Pattern == "DELETE /api/chats/pair" {
			dealDetail = commsAuditDetail(r) // кому написал или чью переписку смотрел (messages.go)
		}
		if r.Pattern == "GET /api/attachments/{id}" {
			db.QueryRow(`SELECT orig_name FROM attachments WHERE id=?`, pathID(r)).Scan(&dealDetail)
			if r.URL.Query().Get("dl") != "" {
				action = "Скачал файл (сообщения, лента или вуз)"
			}
		}
		f(rec, r, u)
		var sid *int64
		detail := ""
		if dealDetail != "" {
			sid, detail = dealStudent, dealDetail
		}
		if *own != "" {
			detail = *own
		}
		if strings.Contains(r.Pattern, "/api/students/{id}") {
			id := pathID(r)
			sid = &id
		}
		if r.Pattern == "POST /api/tasks" && rec.code < 400 {
			// новая задача: название и студент (tasks.go)
			var t string
			if db.QueryRow(`SELECT title,student_id FROM tasks WHERE author_id=? AND created_at>=? ORDER BY id DESC LIMIT 1`, u.ID, started).Scan(&t, &sid) == nil {
				detail = "«" + trunc(t, 100) + "»"
			}
		}
		if r.Pattern == "POST /api/comms/import" && r.FormValue("commit") != "1" {
			detail = "предпросмотр, ничего не записано" // форму уже разобрал обработчик
		}
		if sid != nil && r.Method != "GET" {
			// подробность берём из истории студента, которую записал сам обработчик
			db.QueryRow(`SELECT action FROM history WHERE student_id=? AND user_id=? AND created_at>=? ORDER BY id DESC LIMIT 1`, *sid, u.ID, started).Scan(&detail)
		}
		if r.Pattern == "GET /api/docs/{id}" {
			var s int64
			var slot, orig string
			if db.QueryRow(`SELECT student_id,slot,orig_name FROM docs WHERE id=?`, pathID(r)).Scan(&s, &slot, &orig) == nil {
				if s != 0 { // 0 — документ без студента (библиотека)
					sid = &s
				}
				if sl := slotByKey(slot); sl != nil {
					detail = sl.Title + " (" + orig + ")"
				}
			}
			if r.URL.Query().Get("dl") != "" {
				action = "Скачал документ"
			}
		}
		if r.Pattern == "POST /api/time/{act}" {
			sid = nil
		}
		if r.Pattern == "POST /api/contracts" {
			// какой договор сохранён — последний, изменённый за время этого запроса
			db.QueryRow(`SELECT client||' · №'||number FROM contracts WHERE updated_at>=? ORDER BY updated_at DESC, id DESC LIMIT 1`, started).Scan(&detail)
		}
		if r.Pattern == "POST /api/returns/{id}/{act}" {
			var s int64
			if db.QueryRow(`SELECT student_id FROM returns WHERE id=?`, pathID(r)).Scan(&s) == nil {
				sid = &s
			}
			if r.PathValue("act") == "approve" {
				detail = "одобрил"
			} else {
				detail = "отклонил"
			}
		}
		if r.Pattern == "PATCH /api/users/{id}" || r.Pattern == "DELETE /api/users/{id}" || strings.HasPrefix(r.Pattern, "POST /api/users/{id}/photo") || strings.HasPrefix(r.Pattern, "DELETE /api/users/{id}/photo") {
			var name string
			db.QueryRow(`SELECT name FROM users WHERE id=?`, pathID(r)).Scan(&name)
			detail = name
		}
		code := rec.code
		if code == 0 {
			code = 200
		}
		// повторное открытие той же карточки в течение 2 минут не дублируем
		if r.Method == "GET" && code < 400 {
			var n int
			db.QueryRow(`SELECT COUNT(*) FROM audit WHERE user_id=? AND action=? AND IFNULL(student_id,0)=? AND detail=? AND at>?`,
				u.ID, action, derefOr(sid, 0), detail, now().Add(-2*time.Minute).Format(tsLayout)).Scan(&n)
			if n > 0 {
				return
			}
		}
		if u.AsBy != 0 { // это сделал директор, войдя под учёткой сотрудника
			detail = strings.TrimSpace(detail + " (сделал директор " + u.AsName + " под учёткой сотрудника)")
		}
		writeAudit(u.ID, clientIP(r).String(), action, sid, detail, code < 400)
	}
}

func writeAudit(uid int64, ip, action string, sid *int64, detail string, ok bool) {
	db.Exec(`INSERT INTO audit(at,user_id,ip,action,student_id,detail,ok) VALUES(?,?,?,?,?,?,?)`, nowS(), uid, ip, action, sid, detail, b2i(ok))
}

type auditRow struct {
	ID      int64  `json:"id"`
	At      string `json:"at"`
	Who     string `json:"who"`
	IP      string `json:"ip"`
	Action  string `json:"action"`
	Student string `json:"student"`
	SID     *int64 `json:"student_id"`
	Detail  string `json:"detail"`
	OK      bool   `json:"ok"`
}

// GET /api/audit?user=&q=&from=&to=&kind=view|change|fail&offset=
func hAudit(w http.ResponseWriter, r *http.Request, u *User) {
	q := r.URL.Query()
	where := []string{"1=1"}
	args := []any{}
	if v, err := strconv.ParseInt(q.Get("user"), 10, 64); err == nil {
		where = append(where, "a.user_id=?")
		args = append(args, v)
	}
	if v := strings.TrimSpace(q.Get("q")); v != "" {
		where = append(where, "(s.name LIKE ? OR a.detail LIKE ? OR a.action LIKE ?)")
		like := "%" + v + "%"
		args = append(args, like, like, like)
	}
	if v, ok := parseDay(q.Get("from")); ok {
		where = append(where, "a.at>=?")
		args = append(args, v.Format(tsLayout))
	}
	if v, ok := parseDay(q.Get("to")); ok {
		where = append(where, "a.at<?")
		args = append(args, v.AddDate(0, 0, 1).Format(tsLayout))
	}
	switch q.Get("kind") {
	case "view":
		where = append(where, "(a.action LIKE 'Открыл%' OR a.action LIKE 'Смотрел%' OR a.action LIKE 'Скачал%')")
	case "change":
		where = append(where, "NOT (a.action LIKE 'Открыл%' OR a.action LIKE 'Смотрел%' OR a.action LIKE 'Скачал%' OR a.action LIKE 'Вход%' OR a.action LIKE 'Выход%' OR a.action LIKE 'Отметил приход' OR a.action LIKE 'Отметил уход' OR a.action IN ('Отошёл','Вернулся'))")
	case "delete":
		where = append(where, "a.action LIKE 'Удалил%'")
	case "fail":
		where = append(where, "a.ok=0")
	}
	off, _ := strconv.Atoi(q.Get("offset"))
	if off < 0 {
		off = 0
	}
	var total int
	db.QueryRow(`SELECT COUNT(*) FROM audit a LEFT JOIN students s ON s.id=a.student_id WHERE `+strings.Join(where, " AND "), args...).Scan(&total)
	rows, err := db.Query(`SELECT a.id,a.at,a.user_id,a.ip,a.action,a.student_id,IFNULL(s.name,''),a.detail,a.ok FROM audit a LEFT JOIN students s ON s.id=a.student_id WHERE `+strings.Join(where, " AND ")+` ORDER BY a.id DESC LIMIT 200 OFFSET ?`, append(args, off)...)
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	defer rows.Close()
	lb := labels()
	names := map[int64]string{}
	nr, _ := db.Query(`SELECT id,name FROM users`)
	for nr.Next() {
		var id int64
		var n string
		nr.Scan(&id, &n)
		names[id] = n
	}
	nr.Close()
	out := []auditRow{}
	for rows.Next() {
		var a auditRow
		var uid int64
		var ok int
		rows.Scan(&a.ID, &a.At, &uid, &a.IP, &a.Action, &a.SID, &a.Student, &a.Detail, &ok)
		a.OK = ok == 1
		switch {
		case uid == 0:
			a.Who = "неизвестный"
		case lb[uid] != "" && names[uid] != "" && !strings.Contains(lb[uid], names[uid]):
			a.Who = lb[uid] + " (" + names[uid] + ")"
		case lb[uid] != "":
			a.Who = lb[uid]
		default:
			a.Who = names[uid]
		}
		if a.SID != nil && a.Student == "" {
			a.Student = "удалён"
		}
		out = append(out, a)
	}
	writeJSON(w, map[string]any{"rows": out, "total": total, "offset": off})
}
