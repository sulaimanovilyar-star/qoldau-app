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
}

// Новые колонки в старых таблицах (для тех, кто обновился с прошлой версии).
var addColumns = [][3]string{
	{"students", "price", "INTEGER NOT NULL DEFAULT 0"},
	{"students", "dir_note", "TEXT NOT NULL DEFAULT ''"},
	{"docs", "enc", "INTEGER NOT NULL DEFAULT 0"},
	{"users", "deleted", "INTEGER NOT NULL DEFAULT 0"}, // удалённая директором учётка: скрыта, вход закрыт, история осталась
	{"students", "city", "TEXT NOT NULL DEFAULT ''"},
	{"students", "program", "TEXT NOT NULL DEFAULT ''"},
	{"students", "intake", "TEXT NOT NULL DEFAULT ''"},
	{"users", "adv_blocked", "INTEGER NOT NULL DEFAULT 0"}, // аванс закрыт директором
	{"users", "adv_reason", "TEXT NOT NULL DEFAULT ''"},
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
