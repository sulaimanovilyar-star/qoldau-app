package main

import (
	"database/sql"
	"strconv"
)

func openDB(path string) (*sql.DB, error) {
	dsn := "file:" + path + "?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"
	d, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	d.SetMaxOpenConns(4)
	return d, d.Ping()
}

var schema = []string{
	`CREATE TABLE IF NOT EXISTS users(
		id INTEGER PRIMARY KEY,
		login TEXT UNIQUE NOT NULL COLLATE NOCASE,
		name TEXT NOT NULL,
		role TEXT NOT NULL,
		pass TEXT NOT NULL DEFAULT '',
		active INTEGER NOT NULL DEFAULT 1,
		salary INTEGER NOT NULL DEFAULT 280000,
		bonus INTEGER NOT NULL DEFAULT 70000,
		failed INTEGER NOT NULL DEFAULT 0,
		locked_until TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL DEFAULT '')`,
	`CREATE TABLE IF NOT EXISTS sessions(
		token TEXT PRIMARY KEY,
		user_id INTEGER NOT NULL,
		created_at TEXT NOT NULL,
		last_seen TEXT NOT NULL,
		ip TEXT NOT NULL DEFAULT '')`,
	`CREATE TABLE IF NOT EXISTS students(
		id INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		phone TEXT NOT NULL DEFAULT '',
		mother_name TEXT NOT NULL DEFAULT '',
		mother_phone TEXT NOT NULL DEFAULT '',
		father_name TEXT NOT NULL DEFAULT '',
		father_phone TEXT NOT NULL DEFAULT '',
		university TEXT NOT NULL DEFAULT '',
		wish TEXT NOT NULL DEFAULT '',
		manager TEXT NOT NULL DEFAULT '',
		kandas INTEGER NOT NULL DEFAULT 0,
		minor INTEGER NOT NULL DEFAULT 0,
		stage INTEGER NOT NULL DEFAULT 0,
		sub INTEGER NOT NULL DEFAULT 0,
		owner_id INTEGER,
		collector_id INTEGER,
		stage_since TEXT NOT NULL,
		deadline TEXT NOT NULL DEFAULT '',
		checks TEXT NOT NULL DEFAULT '{}',
		inv_univ TEXT NOT NULL DEFAULT '',
		inv_no TEXT NOT NULL DEFAULT '',
		inv_reg TEXT NOT NULL DEFAULT '',
		inv_pay TEXT NOT NULL DEFAULT '',
		inv_arr TEXT NOT NULL DEFAULT '',
		flight TEXT NOT NULL DEFAULT '',
		group_id INTEGER,
		graduated INTEGER,
		archived INTEGER NOT NULL DEFAULT 0,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL)`,
	`CREATE INDEX IF NOT EXISTS students_owner ON students(owner_id)`,
	`CREATE TABLE IF NOT EXISTS docs(
		id INTEGER PRIMARY KEY,
		student_id INTEGER NOT NULL,
		slot TEXT NOT NULL,
		version INTEGER NOT NULL,
		orig_name TEXT NOT NULL,
		path TEXT NOT NULL,
		size INTEGER NOT NULL,
		mime TEXT NOT NULL DEFAULT '',
		uploaded_by INTEGER NOT NULL,
		uploaded_at TEXT NOT NULL)`,
	`CREATE INDEX IF NOT EXISTS docs_student ON docs(student_id)`,
	`CREATE TABLE IF NOT EXISTS comments(
		id INTEGER PRIMARY KEY,
		student_id INTEGER NOT NULL,
		user_id INTEGER NOT NULL,
		text TEXT NOT NULL,
		created_at TEXT NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS history(
		id INTEGER PRIMARY KEY,
		student_id INTEGER NOT NULL,
		user_id INTEGER NOT NULL,
		action TEXT NOT NULL,
		created_at TEXT NOT NULL)`,
	`CREATE INDEX IF NOT EXISTS history_student ON history(student_id)`,
	`CREATE TABLE IF NOT EXISTS returns(
		id INTEGER PRIMARY KEY,
		student_id INTEGER NOT NULL,
		from_user INTEGER NOT NULL,
		to_user INTEGER NOT NULL,
		from_stage INTEGER NOT NULL,
		to_stage INTEGER NOT NULL,
		reason TEXT NOT NULL,
		status TEXT NOT NULL DEFAULT 'pending',
		created_at TEXT NOT NULL,
		resolved_at TEXT NOT NULL DEFAULT '',
		resolved_by INTEGER)`,
	`CREATE TABLE IF NOT EXISTS groups_(
		id INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		route TEXT NOT NULL DEFAULT '',
		flight_date TEXT NOT NULL DEFAULT '',
		owner_id INTEGER NOT NULL,
		created_at TEXT NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS workdays(
		user_id INTEGER NOT NULL,
		day TEXT NOT NULL,
		came TEXT NOT NULL DEFAULT '',
		left_at TEXT NOT NULL DEFAULT '',
		last_ping TEXT NOT NULL DEFAULT '',
		PRIMARY KEY(user_id, day))`,
	`CREATE TABLE IF NOT EXISTS aways(
		id INTEGER PRIMARY KEY,
		user_id INTEGER NOT NULL,
		day TEXT NOT NULL,
		kind TEXT NOT NULL,
		start TEXT NOT NULL,
		end_at TEXT NOT NULL DEFAULT '')`,
	`CREATE TABLE IF NOT EXISTS violations(
		id INTEGER PRIMARY KEY,
		user_id INTEGER NOT NULL,
		day TEXT NOT NULL,
		kind TEXT NOT NULL,
		minutes INTEGER NOT NULL DEFAULT 0,
		student_id INTEGER,
		ref TEXT NOT NULL DEFAULT '',
		note TEXT NOT NULL DEFAULT '',
		excused INTEGER NOT NULL DEFAULT 0,
		created_at TEXT NOT NULL)`,
	`CREATE INDEX IF NOT EXISTS violations_user ON violations(user_id, day)`,
	`CREATE TABLE IF NOT EXISTS settings(key TEXT PRIMARY KEY, value TEXT NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS handoffs(
		id INTEGER PRIMARY KEY,
		student_id INTEGER NOT NULL,
		stage INTEGER NOT NULL,
		owner_id INTEGER,
		at TEXT NOT NULL)`,
	`CREATE INDEX IF NOT EXISTS handoffs_student ON handoffs(student_id)`,
	`CREATE TABLE IF NOT EXISTS audit(
		id INTEGER PRIMARY KEY,
		at TEXT NOT NULL,
		user_id INTEGER NOT NULL,
		ip TEXT NOT NULL DEFAULT '',
		action TEXT NOT NULL,
		student_id INTEGER,
		detail TEXT NOT NULL DEFAULT '',
		ok INTEGER NOT NULL DEFAULT 1)`,
	`CREATE INDEX IF NOT EXISTS audit_user ON audit(user_id, at)`,
	`CREATE INDEX IF NOT EXISTS audit_student ON audit(student_id)`,
	`CREATE TABLE IF NOT EXISTS partners(
		id INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		city TEXT NOT NULL DEFAULT '',
		programs TEXT NOT NULL DEFAULT '',
		contact TEXT NOT NULL DEFAULT '',
		phone TEXT NOT NULL DEFAULT '',
		email TEXT NOT NULL DEFAULT '',
		price TEXT NOT NULL DEFAULT '',
		commission TEXT NOT NULL DEFAULT '',
		note TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL)`,
	// Продажи (перенос из Бугмашины): сделки, оплаты, возвраты, график оплаты долга.
	// Видит и меняет только директор.
	`CREATE TABLE IF NOT EXISTS deals(
		id INTEGER PRIMARY KEY,
		ext_id TEXT NOT NULL DEFAULT '',
		client_id TEXT NOT NULL DEFAULT '',
		client TEXT NOT NULL DEFAULT '',
		phone TEXT NOT NULL DEFAULT '',
		student_id INTEGER REFERENCES students(id) ON DELETE SET NULL,
		date TEXT NOT NULL DEFAULT '',
		period TEXT NOT NULL DEFAULT '',
		contract_no TEXT NOT NULL DEFAULT '',
		program TEXT NOT NULL DEFAULT '',
		amount INTEGER NOT NULL DEFAULT 0,
		manager TEXT NOT NULL DEFAULT '',
		no_commission INTEGER NOT NULL DEFAULT 0,
		resolution TEXT NOT NULL DEFAULT '',
		legacy_paid INTEGER NOT NULL DEFAULT 0,
		legacy_guess INTEGER NOT NULL DEFAULT 0,
		note TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		imported_at TEXT NOT NULL DEFAULT '',
		edited INTEGER NOT NULL DEFAULT 0)`, // 1 — сделку правили в Qoldau: повторный перенос её не трогает
	`CREATE UNIQUE INDEX IF NOT EXISTS deals_ext ON deals(ext_id) WHERE ext_id<>''`,
	`CREATE INDEX IF NOT EXISTS deals_student ON deals(student_id)`,
	`CREATE TABLE IF NOT EXISTS deal_payments(
		id INTEGER PRIMARY KEY,
		deal_id INTEGER NOT NULL REFERENCES deals(id) ON DELETE CASCADE,
		date TEXT NOT NULL DEFAULT '',
		amount INTEGER NOT NULL,
		method TEXT NOT NULL DEFAULT '',
		installment INTEGER NOT NULL DEFAULT 0,
		note TEXT NOT NULL DEFAULT '')`,
	`CREATE INDEX IF NOT EXISTS deal_payments_deal ON deal_payments(deal_id)`,
	`CREATE TABLE IF NOT EXISTS deal_refunds(
		id INTEGER PRIMARY KEY,
		deal_id INTEGER NOT NULL REFERENCES deals(id) ON DELETE CASCADE,
		date TEXT NOT NULL DEFAULT '',
		amount INTEGER NOT NULL,
		reason TEXT NOT NULL DEFAULT '')`,
	`CREATE INDEX IF NOT EXISTS deal_refunds_deal ON deal_refunds(deal_id)`,
	`CREATE TABLE IF NOT EXISTS deal_plan(
		id INTEGER PRIMARY KEY,
		deal_id INTEGER NOT NULL REFERENCES deals(id) ON DELETE CASCADE,
		due TEXT NOT NULL,
		amount INTEGER NOT NULL,
		note TEXT NOT NULL DEFAULT '')`,
	`CREATE INDEX IF NOT EXISTS deal_plan_deal ON deal_plan(deal_id)`,
	// Расходы компании (перенос из Бугмашины). Только директор.
	`CREATE TABLE IF NOT EXISTS expenses(
		id INTEGER PRIMARY KEY,
		ext_id TEXT NOT NULL DEFAULT '',
		date TEXT NOT NULL DEFAULT '',
		period TEXT NOT NULL DEFAULT '',
		category TEXT NOT NULL DEFAULT '',
		item TEXT NOT NULL DEFAULT '',
		amount INTEGER NOT NULL DEFAULT 0,
		vendor TEXT NOT NULL DEFAULT '',
		department TEXT NOT NULL DEFAULT '',
		note TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		imported_at TEXT NOT NULL DEFAULT '',
		edited INTEGER NOT NULL DEFAULT 0)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS expenses_ext ON expenses(ext_id) WHERE ext_id<>''`,
	`CREATE INDEX IF NOT EXISTS expenses_period ON expenses(period)`,
	// Аванс сотрудника (перенос из Бугмашины): заявки и решения директора.
	`CREATE TABLE IF NOT EXISTS advances(
		id INTEGER PRIMARY KEY,
		ext_id TEXT NOT NULL DEFAULT '',
		user_id INTEGER REFERENCES users(id),
		emp_name TEXT NOT NULL DEFAULT '',
		amount INTEGER NOT NULL,
		comment TEXT NOT NULL DEFAULT '',
		method TEXT NOT NULL DEFAULT 'cash',
		kaspi_phone TEXT NOT NULL DEFAULT '',
		urgent INTEGER NOT NULL DEFAULT 0,
		week TEXT NOT NULL,
		month TEXT NOT NULL,
		status TEXT NOT NULL,
		reason TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL,
		decided_at TEXT NOT NULL DEFAULT '',
		decided_by INTEGER,
		paid_at TEXT NOT NULL DEFAULT '')`,
	`CREATE UNIQUE INDEX IF NOT EXISTS advances_ext ON advances(ext_id) WHERE ext_id<>''`,
	`CREATE INDEX IF NOT EXISTS advances_user ON advances(user_id, month)`,
	// Обучение (языковая школа, перенос из Бугмашины): группы, ученики, отметки уроков, отчёты учителя.
	`CREATE TABLE IF NOT EXISTS lang_groups(
		id INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		teacher_id INTEGER REFERENCES users(id),
		level TEXT NOT NULL DEFAULT '',
		schedule TEXT NOT NULL DEFAULT '',
		note TEXT NOT NULL DEFAULT '',
		archived INTEGER NOT NULL DEFAULT 0,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS lang_students(
		id INTEGER PRIMARY KEY,
		ext_id TEXT NOT NULL DEFAULT '',
		name TEXT NOT NULL,
		phone TEXT NOT NULL DEFAULT '',
		parent_name TEXT NOT NULL DEFAULT '',
		parent_phone TEXT NOT NULL DEFAULT '',
		program TEXT NOT NULL DEFAULT '4+1',
		level TEXT NOT NULL DEFAULT '',
		group_id INTEGER REFERENCES lang_groups(id) ON DELETE SET NULL,
		teacher_id INTEGER REFERENCES users(id),
		ext_teacher TEXT NOT NULL DEFAULT '',
		deal_id INTEGER REFERENCES deals(id) ON DELETE SET NULL,
		deal_ext TEXT NOT NULL DEFAULT '',
		start_date TEXT NOT NULL DEFAULT '',
		end_date TEXT NOT NULL DEFAULT '',
		schedule TEXT NOT NULL DEFAULT '',
		notes TEXT NOT NULL DEFAULT '',
		plan INTEGER NOT NULL DEFAULT 12,
		archived INTEGER NOT NULL DEFAULT 0,
		deleted INTEGER NOT NULL DEFAULT 0,
		auto INTEGER NOT NULL DEFAULT 0,
		created_by INTEGER,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL)`, // auto=1 — заведён сам из сделки 4+1 и ещё не правился
	`CREATE UNIQUE INDEX IF NOT EXISTS lang_students_ext ON lang_students(ext_id) WHERE ext_id<>''`,
	`CREATE UNIQUE INDEX IF NOT EXISTS lang_students_deal ON lang_students(deal_id) WHERE deal_id IS NOT NULL`,
	`CREATE INDEX IF NOT EXISTS lang_students_teacher ON lang_students(teacher_id)`,
	`CREATE TABLE IF NOT EXISTS lang_marks(
		id INTEGER PRIMARY KEY,
		ext_id TEXT NOT NULL DEFAULT '',
		student_id INTEGER NOT NULL REFERENCES lang_students(id) ON DELETE CASCADE,
		day TEXT NOT NULL,
		status TEXT NOT NULL,
		score INTEGER,
		homework INTEGER,
		topic TEXT NOT NULL DEFAULT '',
		note TEXT NOT NULL DEFAULT '',
		teacher_id INTEGER,
		group_id INTEGER,
		by_user INTEGER,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		UNIQUE(student_id, day))`, // teacher_id — кто провёл урок: ему идёт урок-кредит, даже если ученика потом передали
	`CREATE UNIQUE INDEX IF NOT EXISTS lang_marks_ext ON lang_marks(ext_id) WHERE ext_id<>''`,
	`CREATE INDEX IF NOT EXISTS lang_marks_day ON lang_marks(day)`,
	`CREATE TABLE IF NOT EXISTS lang_reports(
		id INTEGER PRIMARY KEY,
		ext_id TEXT NOT NULL DEFAULT '',
		student_id INTEGER NOT NULL REFERENCES lang_students(id) ON DELETE CASCADE,
		period_start TEXT NOT NULL,
		period_end TEXT NOT NULL,
		summary TEXT NOT NULL DEFAULT '',
		achievements TEXT NOT NULL DEFAULT '',
		weaknesses TEXT NOT NULL DEFAULT '',
		behavior TEXT NOT NULL DEFAULT '',
		recommendations TEXT NOT NULL DEFAULT '',
		score INTEGER,
		author_id INTEGER,
		author TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS lang_reports_ext ON lang_reports(ext_id) WHERE ext_id<>''`,
	`CREATE INDEX IF NOT EXISTS lang_reports_student ON lang_reports(student_id)`,
	`CREATE TABLE IF NOT EXISTS lang_teacher_log(
		id INTEGER PRIMARY KEY,
		ext_id TEXT NOT NULL DEFAULT '',
		student_id INTEGER NOT NULL REFERENCES lang_students(id) ON DELETE CASCADE,
		old_teacher TEXT NOT NULL DEFAULT '',
		new_teacher TEXT NOT NULL DEFAULT '',
		by_id INTEGER,
		by_name TEXT NOT NULL DEFAULT '',
		reason TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS lang_teacher_log_ext ON lang_teacher_log(ext_id) WHERE ext_id<>''`,
	`CREATE INDEX IF NOT EXISTS lang_teacher_log_student ON lang_teacher_log(student_id)`,
	// Задачи (перенос из Бугмашины, tasks.go). Видят постановщик, исполнитель и директор.
	`CREATE TABLE IF NOT EXISTS tasks(
		id INTEGER PRIMARY KEY,
		ext_id TEXT NOT NULL DEFAULT '',
		title TEXT NOT NULL,
		body TEXT NOT NULL DEFAULT '',
		importance TEXT NOT NULL DEFAULT 'normal',
		status TEXT NOT NULL DEFAULT 'todo',
		author_id INTEGER REFERENCES users(id),
		author_name TEXT NOT NULL DEFAULT '',
		assignee_id INTEGER REFERENCES users(id),
		assignee_name TEXT NOT NULL DEFAULT '',
		student_id INTEGER REFERENCES students(id) ON DELETE SET NULL,
		client TEXT NOT NULL DEFAULT '',
		due TEXT NOT NULL DEFAULT '',
		seen_at TEXT NOT NULL DEFAULT '',
		started_at TEXT NOT NULL DEFAULT '',
		done_at TEXT NOT NULL DEFAULT '',
		result TEXT NOT NULL DEFAULT '',
		cancelled_at TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		imported_at TEXT NOT NULL DEFAULT '')`,
	`CREATE UNIQUE INDEX IF NOT EXISTS tasks_ext ON tasks(ext_id) WHERE ext_id<>''`,
	// возвраты (refunds.go): студента отправили юристу или юрист взял его сам; открытый возврат у студента один
	`CREATE TABLE IF NOT EXISTS refund_cases(
		id INTEGER PRIMARY KEY,
		student_id INTEGER NOT NULL,
		status TEXT NOT NULL DEFAULT 'new',
		reason TEXT NOT NULL DEFAULT '',
		lawyer_id INTEGER,
		sent_by INTEGER NOT NULL,
		created_at TEXT NOT NULL,
		taken_at TEXT NOT NULL DEFAULT '',
		closed_at TEXT NOT NULL DEFAULT '',
		note TEXT NOT NULL DEFAULT '')`,
	`CREATE UNIQUE INDEX IF NOT EXISTS refund_open ON refund_cases(student_id) WHERE status IN ('new','work')`,
	`CREATE INDEX IF NOT EXISTS tasks_assignee ON tasks(assignee_id, status)`,
	`CREATE INDEX IF NOT EXISTS tasks_author ON tasks(author_id)`,
	`CREATE INDEX IF NOT EXISTS tasks_student ON tasks(student_id)`,
	`CREATE TABLE IF NOT EXISTS task_log(
		id INTEGER PRIMARY KEY,
		task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
		user_id INTEGER,
		text TEXT NOT NULL,
		at TEXT NOT NULL)`,
	`CREATE INDEX IF NOT EXISTS task_log_task ON task_log(task_id)`,
	// Лента (feed.go): объявления, записи сотрудников и события цепочки.
	// audience — кому видна запись (JSON со списком учёток); пусто — всем. Директор видит всё.
	`CREATE TABLE IF NOT EXISTS feed_posts(
		id INTEGER PRIMARY KEY,
		ext_id TEXT NOT NULL DEFAULT '',
		kind TEXT NOT NULL DEFAULT 'post',
		author_id INTEGER REFERENCES users(id),
		author_name TEXT NOT NULL DEFAULT '',
		body TEXT NOT NULL DEFAULT '',
		important INTEGER NOT NULL DEFAULT 0,
		pinned INTEGER NOT NULL DEFAULT 0,
		mentions TEXT NOT NULL DEFAULT '[]',
		audience TEXT NOT NULL DEFAULT '',
		student_id INTEGER REFERENCES students(id) ON DELETE SET NULL,
		repost_of INTEGER REFERENCES feed_posts(id) ON DELETE SET NULL,
		created_at TEXT NOT NULL,
		imported_at TEXT NOT NULL DEFAULT '')`,
	`CREATE UNIQUE INDEX IF NOT EXISTS feed_posts_ext ON feed_posts(ext_id) WHERE ext_id<>''`,
	`CREATE TABLE IF NOT EXISTS feed_comments(
		id INTEGER PRIMARY KEY,
		ext_id TEXT NOT NULL DEFAULT '',
		post_id INTEGER NOT NULL REFERENCES feed_posts(id) ON DELETE CASCADE,
		parent_id INTEGER REFERENCES feed_comments(id) ON DELETE CASCADE,
		author_id INTEGER REFERENCES users(id),
		author_name TEXT NOT NULL DEFAULT '',
		body TEXT NOT NULL,
		mentions TEXT NOT NULL DEFAULT '[]',
		created_at TEXT NOT NULL,
		imported_at TEXT NOT NULL DEFAULT '')`,
	`CREATE UNIQUE INDEX IF NOT EXISTS feed_comments_ext ON feed_comments(ext_id) WHERE ext_id<>''`,
	`CREATE INDEX IF NOT EXISTS feed_comments_post ON feed_comments(post_id)`,
	`CREATE TABLE IF NOT EXISTS feed_likes(
		post_id INTEGER NOT NULL REFERENCES feed_posts(id) ON DELETE CASCADE,
		user_id INTEGER NOT NULL REFERENCES users(id),
		PRIMARY KEY(post_id, user_id))`,
	`CREATE TABLE IF NOT EXISTS feed_acks(
		post_id INTEGER NOT NULL REFERENCES feed_posts(id) ON DELETE CASCADE,
		user_id INTEGER NOT NULL REFERENCES users(id),
		at TEXT NOT NULL,
		PRIMARY KEY(post_id, user_id))`,
	// Сообщения (messages.go): room 'dm' — личная переписка двоих, 'all' — общий чат.
	`CREATE TABLE IF NOT EXISTS messages(
		id INTEGER PRIMARY KEY,
		ext_id TEXT NOT NULL DEFAULT '',
		room TEXT NOT NULL DEFAULT 'dm',
		sender_id INTEGER REFERENCES users(id),
		sender_name TEXT NOT NULL DEFAULT '',
		recipient_id INTEGER REFERENCES users(id),
		recipient_name TEXT NOT NULL DEFAULT '',
		body TEXT NOT NULL DEFAULT '',
		important INTEGER NOT NULL DEFAULT 0,
		read_at TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL,
		deleted_at TEXT NOT NULL DEFAULT '',
		deleted_by INTEGER,
		imported_at TEXT NOT NULL DEFAULT '')`,
	`CREATE UNIQUE INDEX IF NOT EXISTS messages_ext ON messages(ext_id) WHERE ext_id<>''`,
	`CREATE INDEX IF NOT EXISTS messages_pair ON messages(room, sender_id, recipient_id)`,
	`CREATE INDEX IF NOT EXISTS messages_unread ON messages(recipient_id, read_at)`,
	// Файлы в сообщениях и ленте: лежат зашифрованными в data/files/chat, смотрятся только в программе.
	`CREATE TABLE IF NOT EXISTS attachments(
		id INTEGER PRIMARY KEY,
		owner_kind TEXT NOT NULL DEFAULT '',
		owner_id INTEGER,
		orig_name TEXT NOT NULL,
		path TEXT NOT NULL,
		size INTEGER NOT NULL,
		mime TEXT NOT NULL DEFAULT '',
		uploaded_by INTEGER NOT NULL,
		uploaded_at TEXT NOT NULL)`,
	`CREATE INDEX IF NOT EXISTS attachments_owner ON attachments(owner_kind, owner_id)`,
	// До какого места пользователь прочитал ленту и общий чат (значки в меню).
	`CREATE TABLE IF NOT EXISTS read_marks(
		user_id INTEGER NOT NULL,
		box TEXT NOT NULL,
		last_id INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY(user_id, box))`,
	// Зарплата и бонусы продажников (перенос из Бугмашины, salespay.go). Только директор,
	// продажник видит лишь свою строку.
	`CREATE TABLE IF NOT EXISTS sp_depts(
		id INTEGER PRIMARY KEY,
		ext_id TEXT NOT NULL DEFAULT '',
		name TEXT NOT NULL,
		kind TEXT NOT NULL DEFAULT 'sales',
		plan INTEGER NOT NULL DEFAULT 0,
		color TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS sp_depts_ext ON sp_depts(ext_id) WHERE ext_id<>''`,
	`CREATE TABLE IF NOT EXISTS sp_staff(
		id INTEGER PRIMARY KEY,
		ext_id TEXT NOT NULL DEFAULT '',
		user_id INTEGER REFERENCES users(id),
		name TEXT NOT NULL,
		position TEXT NOT NULL DEFAULT '',
		kind TEXT NOT NULL DEFAULT 'manager',
		dept_id INTEGER REFERENCES sp_depts(id) ON DELETE SET NULL,
		salary INTEGER NOT NULL DEFAULT 0,
		hire_date TEXT NOT NULL DEFAULT '',
		salary_from TEXT NOT NULL DEFAULT '',
		archived_from TEXT NOT NULL DEFAULT '',
		rule TEXT NOT NULL DEFAULT '{}',
		edited INTEGER NOT NULL DEFAULT 0,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS sp_staff_ext ON sp_staff(ext_id) WHERE ext_id<>''`,
	`CREATE UNIQUE INDEX IF NOT EXISTS sp_staff_user ON sp_staff(user_id) WHERE user_id IS NOT NULL`,
	`CREATE TABLE IF NOT EXISTS sp_entries(
		staff_id INTEGER NOT NULL REFERENCES sp_staff(id) ON DELETE CASCADE,
		month TEXT NOT NULL,
		status TEXT NOT NULL DEFAULT 'draft',
		bonus INTEGER NOT NULL DEFAULT 0,
		deduction INTEGER NOT NULL DEFAULT 0,
		note TEXT NOT NULL DEFAULT '',
		edited INTEGER NOT NULL DEFAULT 0,
		updated_at TEXT NOT NULL DEFAULT '',
		PRIMARY KEY(staff_id, month))`,
	`CREATE TABLE IF NOT EXISTS sp_items(
		id INTEGER PRIMARY KEY,
		ext_id TEXT NOT NULL DEFAULT '',
		staff_id INTEGER NOT NULL REFERENCES sp_staff(id) ON DELETE CASCADE,
		month TEXT NOT NULL,
		kind TEXT NOT NULL,
		amount INTEGER NOT NULL,
		date TEXT NOT NULL DEFAULT '',
		note TEXT NOT NULL DEFAULT '',
		by_user INTEGER,
		created_at TEXT NOT NULL)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS sp_items_ext ON sp_items(ext_id) WHERE ext_id<>''`,
	`CREATE INDEX IF NOT EXISTS sp_items_staff ON sp_items(staff_id, month)`,
	`CREATE TABLE IF NOT EXISTS sp_payouts(
		id INTEGER PRIMARY KEY,
		ext_id TEXT NOT NULL DEFAULT '',
		staff_id INTEGER NOT NULL REFERENCES sp_staff(id) ON DELETE CASCADE,
		month TEXT NOT NULL,
		kind TEXT NOT NULL,
		week TEXT NOT NULL DEFAULT '',
		amount INTEGER,
		paid_at TEXT NOT NULL,
		paid_by TEXT NOT NULL DEFAULT '',
		batch TEXT NOT NULL DEFAULT '')`, // amount NULL — перенесённая неделя: выплачен весь бонус недели, как в Бугмашине
	`CREATE UNIQUE INDEX IF NOT EXISTS sp_payouts_week ON sp_payouts(staff_id, week) WHERE kind='week'`,
	`CREATE UNIQUE INDEX IF NOT EXISTS sp_payouts_ext ON sp_payouts(ext_id) WHERE ext_id<>''`,
	`CREATE TABLE IF NOT EXISTS sp_weeks(
		week TEXT PRIMARY KEY,
		month TEXT NOT NULL,
		num INTEGER NOT NULL DEFAULT 0,
		note TEXT NOT NULL DEFAULT '',
		set_by TEXT NOT NULL DEFAULT '',
		set_at TEXT NOT NULL DEFAULT '')`,
	`CREATE TABLE IF NOT EXISTS sp_closed(
		month TEXT PRIMARY KEY,
		data TEXT NOT NULL DEFAULT '',
		closed_at TEXT NOT NULL,
		closed_by TEXT NOT NULL DEFAULT '')`,
	`CREATE TABLE IF NOT EXISTS sp_snap(
		month TEXT PRIMARY KEY,
		staff TEXT NOT NULL,
		depts TEXT NOT NULL,
		source TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS contracts(
		id INTEGER PRIMARY KEY,
		deal_id INTEGER REFERENCES deals(id) ON DELETE SET NULL,
		template TEXT NOT NULL,
		lang TEXT NOT NULL DEFAULT 'ru',
		number TEXT NOT NULL DEFAULT '',
		client TEXT NOT NULL DEFAULT '',
		amount INTEGER NOT NULL DEFAULT 0,
		fields TEXT NOT NULL DEFAULT '{}',
		created_by INTEGER,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL)`,
	`CREATE INDEX IF NOT EXISTS contracts_deal ON contracts(deal_id)`,
	// Библиотека документов: журнал действий с документом (статус, сроки, комментарии, перенос, удаление).
	// Загрузки в журнал не пишутся отдельно — они видны по самим документам (кто и когда загрузил).
	`CREATE TABLE IF NOT EXISTS doc_log(
		id INTEGER PRIMARY KEY,
		doc_id INTEGER NOT NULL,
		student_id INTEGER NOT NULL DEFAULT 0,
		user_id INTEGER NOT NULL DEFAULT 0,
		who TEXT NOT NULL DEFAULT '',
		action TEXT NOT NULL,
		detail TEXT NOT NULL DEFAULT '',
		at TEXT NOT NULL,
		ext_id TEXT NOT NULL DEFAULT '')`,
	`CREATE INDEX IF NOT EXISTS doc_log_doc ON doc_log(doc_id)`,
	`CREATE UNIQUE INDEX IF NOT EXISTS doc_log_ext ON doc_log(ext_id) WHERE ext_id<>''`,
	// Выплаты зарплаты (paypay.go): директор отмечает, сколько выплатил за месяц (целиком или частями).
	`CREATE TABLE IF NOT EXISTS salary_payments(
		id INTEGER PRIMARY KEY,
		user_id INTEGER NOT NULL REFERENCES users(id),
		month TEXT NOT NULL,
		amount INTEGER NOT NULL,
		paid_on TEXT NOT NULL,
		note TEXT NOT NULL DEFAULT '',
		created_by INTEGER,
		created_at TEXT NOT NULL)`,
	`CREATE INDEX IF NOT EXISTS salary_payments_um ON salary_payments(user_id, month)`,
	// Бухгалтерия (finance.go): остаток на счёте на начало и переводы между счетами (касса, Kaspi, банк)
	`CREATE TABLE IF NOT EXISTS fin_moves(
		id INTEGER PRIMARY KEY,
		kind TEXT NOT NULL,
		date TEXT NOT NULL,
		from_acc TEXT NOT NULL DEFAULT '',
		to_acc TEXT NOT NULL DEFAULT '',
		amount INTEGER NOT NULL,
		note TEXT NOT NULL DEFAULT '',
		created_by INTEGER,
		created_at TEXT NOT NULL)`,
	// фото для новогоднего поздравления на весь экран (nygreet.go): одно на всю программу
	`CREATE TABLE IF NOT EXISTS ny_photo(
		id INTEGER PRIMARY KEY CHECK(id=1),
		data BLOB NOT NULL,
		v TEXT NOT NULL)`,
	// Личные настройки сотрудника, общие для всех компьютеров (вкладки браузера).
	`CREATE TABLE IF NOT EXISTS user_prefs(
		user_id INTEGER NOT NULL,
		key TEXT NOT NULL,
		value TEXT NOT NULL,
		PRIMARY KEY(user_id, key))`,
	// «Мои клиенты» у продажника: черновик клиента до отправки в «Сбор документов» (salesclients.go).
	`CREATE TABLE IF NOT EXISTS sales_clients(
		id INTEGER PRIMARY KEY,
		user_id INTEGER NOT NULL,
		deal_id INTEGER,
		student_id INTEGER,
		data TEXT NOT NULL DEFAULT '{}',
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		sent_at TEXT NOT NULL DEFAULT '')`,
	`CREATE INDEX IF NOT EXISTS sales_clients_user ON sales_clients(user_id)`,
	// компьютеры сотрудников для «Обновлений» (clientinfo.go): номер «ПК-N», адрес, версия, когда был на связи
	`CREATE TABLE IF NOT EXISTS client_pcs(
		user_id INTEGER PRIMARY KEY,
		no INTEGER NOT NULL,
		ip TEXT NOT NULL DEFAULT '',
		ver TEXT NOT NULL DEFAULT '',
		kind TEXT NOT NULL DEFAULT '',
		kiosk INTEGER NOT NULL DEFAULT 0,
		seen TEXT NOT NULL DEFAULT '')`,
	// «Журнал сайтов» (weblog.go): какие сайты сотрудник открывал во встроенном браузере и когда.
	// Только домен и заголовок вкладки — ни содержимого страниц, ни переписки.
	`CREATE TABLE IF NOT EXISTS web_log(
		id INTEGER PRIMARY KEY,
		at TEXT NOT NULL,
		user_id INTEGER NOT NULL,
		host TEXT NOT NULL,
		title TEXT NOT NULL DEFAULT '',
		blocked INTEGER NOT NULL DEFAULT 0)`,
	`CREATE INDEX IF NOT EXISTS web_log_user ON web_log(user_id, at)`,
	// «Диск» (disk.go): личные «Мои загрузки» сотрудника — папки и файлы на сервере, зашифрованы.
	// path — файл в data\files\disk (у папок пусто). kind: folder | file. parent_id=0 — корень владельца.
	`CREATE TABLE IF NOT EXISTS disk_nodes(
		id INTEGER PRIMARY KEY,
		owner_id INTEGER NOT NULL,
		parent_id INTEGER NOT NULL DEFAULT 0,
		kind TEXT NOT NULL,
		name TEXT NOT NULL,
		path TEXT NOT NULL DEFAULT '',
		size INTEGER NOT NULL DEFAULT 0,
		mime TEXT NOT NULL DEFAULT '',
		at TEXT NOT NULL)`,
	`CREATE INDEX IF NOT EXISTS disk_nodes_owner ON disk_nodes(owner_id, parent_id)`,
}

// Индексы по колонкам, которые добавляются через addColumns (создаются после них).
var postSchema = []string{
	`CREATE UNIQUE INDEX IF NOT EXISTS users_bm_uid ON users(bm_uid) WHERE bm_uid<>''`,
	`CREATE UNIQUE INDEX IF NOT EXISTS docs_ext ON docs(ext_id) WHERE ext_id<>''`,
	`CREATE UNIQUE INDEX IF NOT EXISTS attachments_ext ON attachments(ext_id) WHERE ext_id<>''`,
}

// ВАЖНО: изменения базы — только добавочные. Новые таблицы, колонки (с DEFAULT) и индексы — можно;
// удалять, переименовывать колонки и таблицы или менять смысл уже записанных данных — нельзя.
// Пока администратор пробует новую версию («Обновить у себя», canary.go), обе версии работают с одной
// базой одновременно: новая дописывает базу при запуске, а прежняя должна продолжать работать как ни в чём
// не бывало. Если когда-нибудь понадобится такое изменение — делать его в два выпуска: сначала версия,
// которая понимает и старое, и новое, потом — та, что переходит на новое.

// Новые колонки в старых таблицах (для тех, кто обновился с прошлой версии).
var addColumns = [][3]string{
	{"messages", "sys", "INTEGER NOT NULL DEFAULT 0"},   // служебное: «зашёл в твою учётку» — у отправителя не считается перепиской (messages.go)
	{"expenses", "account", "TEXT NOT NULL DEFAULT ''"}, // откуда заплатили: cash, kaspi, bank или пусто (finance.go)
	{"users", "email", "TEXT NOT NULL DEFAULT ''"},      // «Мой профиль» (profile.go): почта и телефон видят сам и директор
	{"users", "phone", "TEXT NOT NULL DEFAULT ''"},
	{"users", "photo", "BLOB"}, // фото 256×256 JPEG, его видят все на аватарках
	{"users", "photo_v", "INTEGER NOT NULL DEFAULT 0"},
	{"users", "pass_view", "TEXT NOT NULL DEFAULT ''"},      // пароль сотрудника от администратора — зашифрованным, для «Показать пароль» (passview.go)
	{"users", "see_all", "INTEGER NOT NULL DEFAULT 0"},      // директор разрешил смотреть всех студентов (только смотреть)      // когда поставлено: адрес фото меняется вместе с ним
	{"students", "school", "INTEGER NOT NULL DEFAULT 0"},    // ещё учится в школе: нужна справка из школы и табель (пакет документов)
	{"users", "stud_edit", "INTEGER NOT NULL DEFAULT 0"},    // доступ к «Студентам»: «Смотреть и менять всех» (вместе с see_all)
	{"users", "stud_money", "INTEGER NOT NULL DEFAULT 0"},   // «Видит сумму договора и оплаты» студентов
	{"users", "rop_sells", "INTEGER NOT NULL DEFAULT 0"},    // РОП тоже продаёт: ему можно отдавать лиды (галочка у должности)
	{"users", "teach_watch", "INTEGER NOT NULL DEFAULT 0"},  // «Контроль учителей»: видит раздел «Обучение» целиком, только смотреть (teaching.go)
	{"users", "bm_uid", "TEXT NOT NULL DEFAULT ''"},         // id входа этого человека в Бугмашине: перенос обучения узнаёт учителя по нему (teachimport.go)
	{"users", "net_access", "TEXT NOT NULL DEFAULT ''"},     // вход из дома: yes / no; пусто — как по должности (учителя и директор) (teachnet.go)
	{"users", "last_seen", "TEXT NOT NULL DEFAULT ''"},      // когда программа этого сотрудника последний раз была на связи: «в сети» и «был в сети» в списке (presence.go)
	{"partners", "program", "TEXT NOT NULL DEFAULT ''"},     // карточка = программа обучения: её название крупно (19.12.2026)
	{"partners", "deadline", "TEXT NOT NULL DEFAULT ''"},    // вузы: дедлайн подачи (ГГГГ-ММ-ДД), его видят продажники
	{"partners", "specialties", "TEXT NOT NULL DEFAULT ''"}, // специальности, по одной в строке
	{"partners", "about", "TEXT NOT NULL DEFAULT ''"},       // о вузе: что рассказать клиенту
	{"students", "price", "INTEGER NOT NULL DEFAULT 0"},
	{"students", "dir_note", "TEXT NOT NULL DEFAULT ''"},
	{"docs", "enc", "INTEGER NOT NULL DEFAULT 0"},
	{"sales_clients", "archived_at", "TEXT NOT NULL DEFAULT ''"}, // РОП убрал клиента продажника в архив (teamclients.go)
	{"users", "deleted", "INTEGER NOT NULL DEFAULT 0"},           // удалённая директором учётка: скрыта, вход закрыт, история осталась
	{"users", "must_change", "INTEGER NOT NULL DEFAULT 0"},       // временный пароль от директора: при входе сотрудник ставит свой (bmusers.go)
	{"students", "city", "TEXT NOT NULL DEFAULT ''"},
	{"students", "program", "TEXT NOT NULL DEFAULT ''"},
	{"students", "intake", "TEXT NOT NULL DEFAULT ''"},
	{"users", "adv_blocked", "INTEGER NOT NULL DEFAULT 0"}, // аванс закрыт директором
	{"users", "adv_reason", "TEXT NOT NULL DEFAULT ''"},
	// библиотека документов (doclib.go). student_id=0 — документ без студента (видит только директор)
	{"docs", "status", "TEXT NOT NULL DEFAULT ''"}, // '' загружен, review, accepted, needs_fix, rejected
	{"docs", "status_note", "TEXT NOT NULL DEFAULT ''"},
	{"docs", "checked_by", "INTEGER"},
	{"docs", "checked_name", "TEXT NOT NULL DEFAULT ''"}, // кто проверил (имя на тот момент; у перенесённых — из Бугмашины)
	{"docs", "checked_at", "TEXT NOT NULL DEFAULT ''"},
	{"docs", "issued_at", "TEXT NOT NULL DEFAULT ''"},
	{"docs", "expires_at", "TEXT NOT NULL DEFAULT ''"},
	{"docs", "title", "TEXT NOT NULL DEFAULT ''"},
	{"docs", "ext_id", "TEXT NOT NULL DEFAULT ''"},                              // id документа в Бугмашине: повторный перенос не создаёт дублей
	{"docs", "sha", "TEXT NOT NULL DEFAULT ''"},                                 // отпечаток содержимого: одинаковые файлы
	{"docs", "src_by", "TEXT NOT NULL DEFAULT ''"},                              // кто загрузил в Бугмашине
	{"deals", "staff_id", "INTEGER REFERENCES sp_staff(id) ON DELETE SET NULL"}, // продажник, которому идёт бонус
	{"deals", "dept_id", "INTEGER REFERENCES sp_depts(id) ON DELETE SET NULL"},
	{"advances", "emp_ext", "TEXT NOT NULL DEFAULT ''"}, // id сотрудника в Бугмашине (для перенесённых без учётки)
	// 1.9.0: вход директора под учёткой сотрудника и выход в конце рабочего дня
	{"sessions", "as_by", "INTEGER"},                       // директор, который вошёл под этой учёткой
	{"sessions", "back_token", "TEXT NOT NULL DEFAULT ''"}, // его собственный вход, куда вернуться
	{"sessions", "kicked", "TEXT NOT NULL DEFAULT ''"},     // программа вышла сама (конец рабочего дня): почему
	// переработка: вход после конца рабочего дня считается отдельно
	{"workdays", "ot_min", "INTEGER NOT NULL DEFAULT 0"},  // минут переработки после повторного входа
	{"workdays", "ot_start", "TEXT NOT NULL DEFAULT ''"},  // идёт переработка с этого времени
	{"workdays", "gap_min", "INTEGER NOT NULL DEFAULT 0"}, // минут между «Закончить работу» и повторным входом в тот же день
	{"feed_likes", "emoji", "TEXT NOT NULL DEFAULT '❤️'"}, // реакция на запись в ленте
	{"attachments", "ext_id", "TEXT NOT NULL DEFAULT ''"}, // файл из Бугмашины (папка/путь в её хранилище): повторный перенос не прикрепляет его ещё раз
}

func addColumn(table, col, def string) error {
	rows, err := db.Query(`SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		return err
	}
	for rows.Next() {
		var n string
		rows.Scan(&n)
		if n == col {
			rows.Close()
			return nil
		}
	}
	rows.Close()
	_, err = db.Exec(`ALTER TABLE ` + table + ` ADD COLUMN ` + col + ` ` + def)
	return err
}

func migrate() error {
	for _, s := range schema {
		if _, err := db.Exec(s); err != nil {
			return err
		}
	}
	for _, c := range addColumns {
		if err := addColumn(c[0], c[1], c[2]); err != nil {
			return err
		}
	}
	for _, s := range postSchema {
		if _, err := db.Exec(s); err != nil {
			return err
		}
	}
	// уведомления «зашёл в твою учётку», записанные до 1.19.2 как обычные сообщения, — служебные
	// сотрудники свой пароль не меняют (пароли ставит администратор): «смени временный пароль» — только у директоров
	db.Exec(`UPDATE users SET must_change=0 WHERE must_change=1 AND role NOT IN ('director','admin')`)
	db.Exec(`UPDATE messages SET sys=1 WHERE sys=0 AND room='dm' AND body LIKE '% зашёл в твою учётку Qoldau в %, чтобы посмотреть или помочь с работой. Это записано в журнал.'`)
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n)
	if n == 0 {
		// Сотрудники регистрируются сами, директор подтверждает и назначает должность.
		if _, err := db.Exec(`INSERT INTO users(login,name,role,created_at) VALUES('director','Директор','director',?)`, nowS()); err != nil {
			return err
		}
	}
	for k, v := range DefaultSettings {
		db.Exec(`INSERT OR IGNORE INTO settings(key,value) VALUES(?,?)`, k, v)
	}
	// выплаты зарплаты программа ведёт с месяца, когда поставили версию 1.9.0: прошлые месяцы уже выплачены
	db.Exec(`UPDATE settings SET value=? WHERE key='pay_track_from' AND value=''`, now().Format("2006-01"))
	return nil
}

func setting(k string) string {
	var v string
	if err := db.QueryRow(`SELECT value FROM settings WHERE key=?`, k).Scan(&v); err != nil {
		return DefaultSettings[k]
	}
	return v
}

func settingInt(k string) int {
	n, err := strconv.Atoi(setting(k))
	if err != nil {
		n, _ = strconv.Atoi(DefaultSettings[k])
	}
	return n
}

func settingFloat(k string) float64 {
	f, err := strconv.ParseFloat(setting(k), 64)
	if err != nil {
		f, _ = strconv.ParseFloat(DefaultSettings[k], 64)
	}
	return f
}

func addHistory(studentID, userID int64, action string) {
	db.Exec(`INSERT INTO history(student_id,user_id,action,created_at) VALUES(?,?,?,?)`, studentID, userID, action, nowS())
}
