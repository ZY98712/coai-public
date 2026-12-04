package connection

import (
	"chat/globals"
	"chat/utils"
	"crypto/tls"
	"database/sql"
	"fmt"
	"strings"

	"github.com/go-sql-driver/mysql"
	_ "github.com/go-sql-driver/mysql"
	_ "github.com/mattn/go-sqlite3"
	"github.com/spf13/viper"
)

var DB *sql.DB

func InitMySQLSafe() *sql.DB {
	ConnectDatabase()

	// using DB as a global variable to point to the latest db connection
	MysqlWorker(DB)
	return DB
}

func getConn() *sql.DB {
	if viper.GetString("mysql.host") == "" {
		globals.SqliteEngine = true
		globals.Warn("[connection] mysql host is not set, using sqlite (~/db/chatnio.db)")
		db, err := sql.Open("sqlite3", utils.FileSafe("./db/chatnio.db"))
		if err != nil {
			panic(err)
		}

		return db
	}

	mysqlUrl := fmt.Sprintf(
		"%s:%s@tcp(%s:%d)/%s",
		viper.GetString("mysql.user"),
		viper.GetString("mysql.password"),
		viper.GetString("mysql.host"),
		viper.GetInt("mysql.port"),
		utils.GetStringConfs("mysql.database", "mysql.db"),
	)
	if viper.GetBool("mysql.tls") {
		mysql.RegisterTLSConfig("tls", &tls.Config{
			MinVersion: tls.VersionTLS12,
			ServerName: viper.GetString("mysql.host"),
		})

		mysqlUrl += "?tls=tls"
	}
	// RowsAffected counts the rows matched, as SQLite does (19.71): MySQL
	// counted only rows whose values changed, so an update that changed
	// nothing looked like a missing row (refunds taking back 0 points, saving
	// an unchanged setting twice) and the INSERT after it failed
	if strings.Contains(mysqlUrl, "?") {
		mysqlUrl += "&clientFoundRows=true"
	} else {
		mysqlUrl += "?clientFoundRows=true"
	}

	// connect to MySQL
	db, err := sql.Open("mysql", mysqlUrl)

	if pingErr := db.Ping(); err != nil || pingErr != nil {
		errMsg := utils.Multi[string](err != nil, utils.GetError(err), utils.GetError(pingErr)) // err.Error() may contain nil pointer
		globals.Warn(
			fmt.Sprintf("[connection] failed to connect to mysql server: %s (message: %s), will retry in 5 seconds",
				viper.GetString("mysql.host"), errMsg,
			),
		)

		utils.Sleep(5000)
		db.Close()

		return getConn()
	}

	globals.Debug(fmt.Sprintf("[connection] connected to mysql server (host: %s)", viper.GetString("mysql.host")))
	return db
}

func ConnectDatabase() *sql.DB {
	db := getConn()

	db.SetMaxOpenConns(512)
	db.SetMaxIdleConns(64)

	// when the database does not answer at startup, MysqlWorker creates the
	// tables once it does (on this same pool)
	tablesReady = db.Ping() == nil
	createTables(db)

	DB = db

	return db
}

var tablesReady bool

func createTables(db *sql.DB) {
	CreateUserTable(db)
	CreateConversationTable(db)
	CreateMaskTable(db)
	CreateSharingTable(db)
	CreatePackageTable(db)
	CreateQuotaTable(db)
	CreateSubscriptionTable(db)
	CreateApiKeyTable(db)
	CreateApiTokenTable(db)
	CreateUsageLogTable(db)
	CreatePaymentOrderTable(db)
	CreateUserPlanTable(db)
	CreateQuotaHoldTable(db)
	CreateModerationLogTable(db)
	CreateAffiliateTables(db)
	CreateVideoJobTable(db)
	CreateMemoryTables(db)
	CreateConversationSummaryTable(db)
	CreateConversationChunkTable(db)
	CreateUserSavingTable(db)
	CreateKnowledgeTables(db)
	CreateInvitationTable(db)
	CreateRedeemTable(db)
	CreateBroadcastTable(db)
	CreateUserSourceTable(db)
	CreateTestAccountTable(db)

	if err := doMigration(db); err != nil {
		fmt.Println(fmt.Sprintf("migration error: %s", err))
	}
}

func InitRootUser(db *sql.DB) {
	// create root user if totally empty
	var count int
	err := globals.QueryRowDb(db, "SELECT COUNT(*) FROM auth").Scan(&count)
	if err != nil {
		globals.Warn(fmt.Sprintf("[service] failed to query user count: %s", err.Error()))
		return
	}

	if count == 0 {
		globals.Debug("[service] no user found, creating root user (username: root, password: chatnio123456, email: root@example.com)")
		_, err := globals.ExecDb(db, `
			INSERT INTO auth (username, password, email, is_admin, bind_id, token)
			VALUES (?, ?, ?, ?, ?, ?)
		`, "root", utils.Sha2Encrypt("chatnio123456"), "root@example.com", true, 0, "root")
		if err != nil {
			globals.Warn(fmt.Sprintf("[service] failed to create root user: %s", err.Error()))
		}
	} else {
		globals.Debug(fmt.Sprintf("[service] %d user(s) found, skip creating root user", count))
	}
}

func CreateUserTable(db *sql.DB) {
	_, err := globals.ExecDb(db, `
		CREATE TABLE IF NOT EXISTS auth (
		  id INT PRIMARY KEY AUTO_INCREMENT,
		  bind_id INT UNIQUE,
		  username VARCHAR(24) UNIQUE,
		  token VARCHAR(255) NOT NULL,
		  email VARCHAR(255) UNIQUE,
		  password VARCHAR(64) NOT NULL,
		  is_admin BOOLEAN DEFAULT FALSE,
		  is_banned BOOLEAN DEFAULT FALSE
		);
	`)
	if err != nil {
		fmt.Println(err)
	}

	InitRootUser(db)
}

func CreatePackageTable(db *sql.DB) {
	_, err := globals.ExecDb(db, `
		CREATE TABLE IF NOT EXISTS package (
		  id INT PRIMARY KEY AUTO_INCREMENT,
		  user_id INT,
		  type VARCHAR(255),
		  created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		  FOREIGN KEY (user_id) REFERENCES auth(id),
		  UNIQUE KEY (user_id, type)
		);
	`)
	if err != nil {
		fmt.Println(err)
	}
}

func CreateQuotaTable(db *sql.DB) {
	_, err := globals.ExecDb(db, `
		CREATE TABLE IF NOT EXISTS quota (
		  id INT PRIMARY KEY AUTO_INCREMENT,
		  user_id INT UNIQUE,
		  quota DECIMAL(24, 6),
		  used DECIMAL(24, 6),
		  created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		  updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		  FOREIGN KEY (user_id) REFERENCES auth(id)
		);
	`)
	if err != nil {
		fmt.Println(err)
	}
}

func CreateConversationTable(db *sql.DB) {
	_, err := globals.ExecDb(db, `
		CREATE TABLE IF NOT EXISTS conversation (
		  id INT PRIMARY KEY AUTO_INCREMENT,
		  user_id INT,
		  conversation_id INT,
		  conversation_name VARCHAR(255),
		  data LONGTEXT,
		  model VARCHAR(255) NOT NULL DEFAULT 'gpt-3.5-turbo-0613',
		  task_id VARCHAR(255) NULL,
		  updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		  UNIQUE KEY (user_id, conversation_id)
		);
	`)
	if err != nil {
		fmt.Println(err)
	}
	widenConversationData(db)

	// auto-delete of old conversations (19.105): days 0 = off; since is when
	// the setting was last changed (counting starts then)
	if _, err := globals.ExecDb(db, `
		CREATE TABLE IF NOT EXISTS conversation_retention (
		  user_id INT PRIMARY KEY,
		  days INT NOT NULL DEFAULT 0,
		  since VARCHAR(32) NOT NULL
		);
	`); err != nil {
		fmt.Println(err)
	}

	// pinned conversations (19.80): kept first in the sidebar
	if _, err := globals.ExecDb(db, `
		CREATE TABLE IF NOT EXISTS conversation_pin (
		  user_id INT NOT NULL,
		  conversation_id INT NOT NULL,
		  pinned_at VARCHAR(32) NOT NULL,
		  PRIMARY KEY (user_id, conversation_id)
		);
	`); err != nil {
		fmt.Println(err)
	}
}

// widenConversationData: conversations keep their pictures inline (1–4 MB
// each), and MEDIUMTEXT stops at 16 MB: a conversation with a few pictures
// could no longer be saved. Existing MySQL tables are widened to LONGTEXT
// once (only that column; the data is kept).
func widenConversationData(db *sql.DB) {
	if globals.SqliteEngine {
		return // SQLite TEXT has no such limit
	}
	var kind string
	err := db.QueryRow(`SELECT DATA_TYPE FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'conversation' AND COLUMN_NAME = 'data'`).Scan(&kind)
	if err != nil || strings.EqualFold(kind, "longtext") {
		return
	}
	if _, err := db.Exec(`ALTER TABLE conversation MODIFY data LONGTEXT`); err != nil {
		globals.Warn(fmt.Sprintf("[database] could not widen conversation.data to LONGTEXT: %s", err))
		return
	}
	globals.Info("[database] conversation.data widened from " + kind + " to LONGTEXT")
}

func CreateMaskTable(db *sql.DB) {
	_, err := globals.ExecDb(db, `
		CREATE TABLE IF NOT EXISTS mask (
		  id INT PRIMARY KEY AUTO_INCREMENT,
		  user_id INT,
		  avatar VARCHAR(255),
		  name VARCHAR(255),
		  description TEXT,
		  context TEXT,
		  created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		  updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		  FOREIGN KEY (user_id) REFERENCES auth(id)
		);
	`)
	if err != nil {
		fmt.Println(err)
	}
}

func CreateSharingTable(db *sql.DB) {
	// refs is an array of message id, separated by comma (-1 means all messages)
	_, err := globals.ExecDb(db, `
		CREATE TABLE IF NOT EXISTS sharing (
		  id INT PRIMARY KEY AUTO_INCREMENT,
		  hash CHAR(32) UNIQUE,
		  user_id INT,
		  conversation_id INT,
		  refs TEXT,
		  updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		  FOREIGN KEY (user_id) REFERENCES auth(id)
		);
	`)
	if err != nil {
		fmt.Println(err)
	}
}

func CreateSubscriptionTable(db *sql.DB) {
	_, err := globals.ExecDb(db, `
		CREATE TABLE IF NOT EXISTS subscription (
		  id INT PRIMARY KEY AUTO_INCREMENT,
		  level INT DEFAULT 1,
		  user_id INT UNIQUE,
		  expired_at DATETIME,
		  created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		  updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		  total_month INT DEFAULT 0,
		  enterprise BOOLEAN DEFAULT FALSE,
		  FOREIGN KEY (user_id) REFERENCES auth(id)
		);
	`)
	if err != nil {
		fmt.Println(err)
	}
}

func CreateApiKeyTable(db *sql.DB) {
	_, err := globals.ExecDb(db, `
		CREATE TABLE IF NOT EXISTS apikey (
		  id INT PRIMARY KEY AUTO_INCREMENT,
		  user_id INT UNIQUE,
		  api_key VARCHAR(255) UNIQUE,
		  created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		  FOREIGN KEY (user_id) REFERENCES auth(id)
		);
	`)
	if err != nil {
		fmt.Println(err)
	}
}

// CreateApiTokenTable stores user sub-keys. Only the SHA-256 hash of a key is
// kept (key_hash); key_preview is a masked form for display.
func CreateApiTokenTable(db *sql.DB) {
	_, err := globals.ExecDb(db, `
		CREATE TABLE IF NOT EXISTS api_token (
		  id INT PRIMARY KEY AUTO_INCREMENT,
		  user_id INT NOT NULL,
		  name VARCHAR(64) NOT NULL,
		  key_hash CHAR(64) NOT NULL UNIQUE,
		  key_preview VARCHAR(32) NOT NULL,
		  quota DECIMAL(24, 6) NOT NULL DEFAULT 0,
		  used_quota DECIMAL(24, 6) NOT NULL DEFAULT 0,
		  infinite_quota BOOLEAN NOT NULL DEFAULT FALSE,
		  expired_at DATETIME NULL,
		  ip_whitelist TEXT,
		  model_whitelist TEXT,
		  disabled BOOLEAN NOT NULL DEFAULT FALSE,
		  rate_limit INT NOT NULL DEFAULT 0,
		  memory_mode INT NOT NULL DEFAULT 0,
		  billing_note BOOLEAN NOT NULL DEFAULT FALSE,
		  knowledge BOOLEAN NOT NULL DEFAULT FALSE,
		  created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		  last_used_at DATETIME NULL,
		  FOREIGN KEY (user_id) REFERENCES auth(id)
		);
	`)
	if err != nil {
		fmt.Println(err)
	}
}

// CreateUsageLogTable stores one row per charged request (web chat and API),
// so users can see what each request and each sub-key cost. token_id is 0
// for requests not made with a sub-key. created_at is written by the
// application in server local time. Rows older than 90 days are removed by
// auth.RecordUsage.
func CreateUsageLogTable(db *sql.DB) {
	columns := `
		  id INT PRIMARY KEY AUTO_INCREMENT,
		  user_id INT NOT NULL,
		  token_id INT NOT NULL DEFAULT 0,
		  agent VARCHAR(16) NOT NULL DEFAULT '',
		  model VARCHAR(128) NOT NULL DEFAULT '',
		  input_tokens INT NOT NULL DEFAULT 0,
		  output_tokens INT NOT NULL DEFAULT 0,
		  cache_read_tokens INT NOT NULL DEFAULT 0,
		  cache_write_tokens INT NOT NULL DEFAULT 0,
		  quota DECIMAL(24, 6) NOT NULL DEFAULT 0,
		  usage_source VARCHAR(16) NOT NULL DEFAULT '',
		  subscription BOOLEAN NOT NULL DEFAULT FALSE,
		  created_at DATETIME NOT NULL,
		  upstream_id VARCHAR(96) NOT NULL DEFAULT '',
		  upstream_model VARCHAR(128) NOT NULL DEFAULT ''`

	if globals.SqliteEngine {
		for _, stmt := range []string{
			`CREATE TABLE IF NOT EXISTS usage_log (` + columns + `)`,
			`CREATE INDEX IF NOT EXISTS idx_usage_user_time ON usage_log (user_id, created_at)`,
			`CREATE INDEX IF NOT EXISTS idx_usage_user_token ON usage_log (user_id, token_id, created_at)`,
			`CREATE INDEX IF NOT EXISTS idx_usage_time ON usage_log (created_at)`,
		} {
			if _, err := globals.ExecDb(db, stmt); err != nil {
				fmt.Println(err)
			}
		}
		addUsageUpstreamColumns(db)
		return
	}

	if _, err := globals.ExecDb(db, `CREATE TABLE IF NOT EXISTS usage_log (`+columns+`,
		  INDEX idx_usage_user_time (user_id, created_at),
		  INDEX idx_usage_user_token (user_id, token_id, created_at),
		  INDEX idx_usage_time (created_at)
		)`); err != nil {
		fmt.Println(err)
	}
	addUsageUpstreamColumns(db)
}

// addUsageUpstreamColumns adds the provider's id and model of each answer
// (19.104) to tables created before them. Re-running reports a duplicate
// column, which is fine.
func addUsageUpstreamColumns(db *sql.DB) {
	for _, column := range []string{
		`upstream_id VARCHAR(96) NOT NULL DEFAULT ''`,
		`upstream_model VARCHAR(128) NOT NULL DEFAULT ''`,
	} {
		if _, err := globals.ExecDb(db, `ALTER TABLE usage_log ADD COLUMN `+column); err != nil &&
			!strings.Contains(strings.ToLower(err.Error()), "duplicate column") {
			fmt.Println(err)
		}
	}
}

// CreatePaymentOrderTable stores top-up orders (package payment). Times are
// written by the application in server local time.
func CreatePaymentOrderTable(db *sql.DB) {
	columns := `
		  id INT PRIMARY KEY AUTO_INCREMENT,
		  order_id VARCHAR(64) NOT NULL UNIQUE,
		  user_id INT NOT NULL,
		  type VARCHAR(16) NOT NULL,
		  amount INT NOT NULL,
		  quota DECIMAL(24, 6) NOT NULL,
		  state VARCHAR(16) NOT NULL DEFAULT 'pending',
		  trade_no VARCHAR(64) NOT NULL DEFAULT '',
		  qr_url TEXT,
		  created_at DATETIME NOT NULL,
		  expired_at DATETIME NOT NULL,
		  paid_at DATETIME NULL`
	if globals.SqliteEngine {
		for _, stmt := range []string{
			`CREATE TABLE IF NOT EXISTS payment_order (` + columns + `)`,
			`CREATE INDEX IF NOT EXISTS idx_payment_user ON payment_order (user_id, created_at)`,
			`CREATE INDEX IF NOT EXISTS idx_payment_time ON payment_order (created_at)`,
		} {
			if _, err := globals.ExecDb(db, stmt); err != nil {
				fmt.Println(err)
			}
		}
		addPaymentRefundColumns(db)
		return
	}
	if _, err := globals.ExecDb(db, `CREATE TABLE IF NOT EXISTS payment_order (`+columns+`,
		  INDEX idx_payment_user (user_id, created_at),
		  INDEX idx_payment_time (created_at)
		)`); err != nil {
		fmt.Println(err)
	}
	addPaymentRefundColumns(db)
}

// addPaymentRefundColumns adds the refund record (version 14) to tables
// created before it. Re-running reports a duplicate column, which is fine.
func addPaymentRefundColumns(db *sql.DB) {
	for _, column := range []string{
		`refunded_at DATETIME NULL`,
		`refund_note VARCHAR(255) NOT NULL DEFAULT ''`,
		`plan_id VARCHAR(64) NOT NULL DEFAULT ''`, // version 19.17: plan orders
	} {
		if _, err := globals.ExecDb(db, `ALTER TABLE payment_order ADD COLUMN `+column); err != nil &&
			!strings.Contains(strings.ToLower(err.Error()), "duplicate column") {
			fmt.Println(err)
		}
	}
}

// CreateAffiliateTables stores the referral program and agents (package
// affiliate). Money is kept in fen (0.01 yuan) as integers.
//   - affiliate_user: a user's invite code, who invited them, and their
//     rebate balance (balance), lifetime rebates (total), and how much was
//     converted to points or withdrawn.
//   - affiliate_commission: one rebate per paid top-up order (order_id is
//     unique, so an order can never pay a rebate twice).
//   - affiliate_withdrawal: cash withdrawal requests reviewed by an admin.
//   - agent_profile / agent_code: agents and the redeem codes they bought.
func CreateAffiliateTables(db *sql.DB) {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS affiliate_user (
		  user_id INT PRIMARY KEY,
		  invite_code VARCHAR(16) NOT NULL UNIQUE,
		  inviter_id INT NOT NULL DEFAULT 0,
		  bound_at DATETIME NULL,
		  balance INT NOT NULL DEFAULT 0,
		  total INT NOT NULL DEFAULT 0,
		  converted INT NOT NULL DEFAULT 0,
		  withdrawn INT NOT NULL DEFAULT 0,
		  created_at DATETIME NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS affiliate_commission (
		  id INT PRIMARY KEY AUTO_INCREMENT,
		  inviter_id INT NOT NULL,
		  invitee_id INT NOT NULL,
		  order_id VARCHAR(64) NOT NULL UNIQUE,
		  paid INT NOT NULL,
		  commission INT NOT NULL,
		  rate DECIMAL(8, 4) NOT NULL,
		  created_at DATETIME NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS affiliate_withdrawal (
		  id INT PRIMARY KEY AUTO_INCREMENT,
		  user_id INT NOT NULL,
		  amount INT NOT NULL,
		  account VARCHAR(255) NOT NULL,
		  state VARCHAR(16) NOT NULL DEFAULT 'pending',
		  note VARCHAR(255) NOT NULL DEFAULT '',
		  created_at DATETIME NOT NULL,
		  processed_at DATETIME NULL
		)`,
		`CREATE TABLE IF NOT EXISTS agent_profile (
		  user_id INT PRIMARY KEY,
		  discount DECIMAL(8, 4) NOT NULL,
		  enabled BOOLEAN NOT NULL DEFAULT TRUE,
		  note VARCHAR(255) NOT NULL DEFAULT '',
		  created_at DATETIME NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS agent_code (
		  code VARCHAR(64) PRIMARY KEY,
		  agent_id INT NOT NULL,
		  quota DECIMAL(16, 4) NOT NULL,
		  cost DECIMAL(24, 6) NOT NULL,
		  created_at DATETIME NOT NULL
		)`,
	}
	indexes := [][2]string{
		{"idx_aff_inviter", "affiliate_user (inviter_id)"},
		{"idx_aff_comm_inviter", "affiliate_commission (inviter_id, created_at)"},
		{"idx_aff_withdraw_user", "affiliate_withdrawal (user_id, created_at)"},
		{"idx_aff_withdraw_state", "affiliate_withdrawal (state, created_at)"},
		{"idx_agent_code_agent", "agent_code (agent_id, created_at)"},
	}
	for _, stmt := range stmts {
		if _, err := globals.ExecDb(db, stmt); err != nil {
			fmt.Println(err)
		}
	}
	for _, idx := range indexes {
		stmt := "CREATE INDEX " + idx[0] + " ON " + idx[1]
		if globals.SqliteEngine {
			stmt = "CREATE INDEX IF NOT EXISTS " + idx[0] + " ON " + idx[1]
		}
		// MySQL has no IF NOT EXISTS for indexes; a duplicate index error on
		// later starts is expected and ignored.
		_, _ = globals.ExecDb(db, stmt)
	}
}

func CreateInvitationTable(db *sql.DB) {
	_, err := globals.ExecDb(db, `
		CREATE TABLE IF NOT EXISTS invitation (
		  id INT PRIMARY KEY AUTO_INCREMENT,
		  code VARCHAR(255) UNIQUE,
		  quota DECIMAL(16, 4),
		  type VARCHAR(255),
		  used BOOLEAN DEFAULT FALSE,
		  used_id INT,
		  created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		  updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		  UNIQUE KEY (used_id, type),
		  FOREIGN KEY (used_id) REFERENCES auth(id)
		);
	`)
	if err != nil {
		fmt.Println(err)
	}
}

func CreateRedeemTable(db *sql.DB) {
	_, err := globals.ExecDb(db, `
		CREATE TABLE IF NOT EXISTS redeem (
		  id INT PRIMARY KEY AUTO_INCREMENT,
		  code VARCHAR(255) UNIQUE,
		  quota DECIMAL(16, 4),
		  used BOOLEAN DEFAULT FALSE,
		  created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		  updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);
	`)
	if err != nil {
		fmt.Println(err)
	}
}

func CreateBroadcastTable(db *sql.DB) {
	_, err := globals.ExecDb(db, `
		CREATE TABLE IF NOT EXISTS broadcast (
		  id INT PRIMARY KEY AUTO_INCREMENT,
		  poster_id INT,
		  content TEXT,
		  created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		  FOREIGN KEY (poster_id) REFERENCES auth(id)
		);
	`)
	if err != nil {
		fmt.Println(err)
	}
}

// CreateVideoJobTable stores background video jobs (/v1/videos): their
// state, the upstream job id and the points held, so a job continues (or
// returns its hold) after a restart.
func CreateVideoJobTable(db *sql.DB) {
	columns := `
		  id VARCHAR(64) NOT NULL PRIMARY KEY,
		  user_id INT NOT NULL,
		  token_id INT NOT NULL DEFAULT 0,
		  model VARCHAR(64) NOT NULL,
		  prompt TEXT,
		  seconds INT NOT NULL DEFAULT 0,
		  resolution VARCHAR(16) NOT NULL DEFAULT '',
		  aspect VARCHAR(16) NOT NULL DEFAULT '',
		  status VARCHAR(16) NOT NULL DEFAULT 'queued',
		  progress INT NOT NULL DEFAULT 0,
		  upstream_id VARCHAR(128) NOT NULL DEFAULT '',
		  reserved DECIMAL(24, 6) NOT NULL DEFAULT 0,
		  quota DECIMAL(24, 6) NOT NULL DEFAULT 0,
		  error VARCHAR(255) NOT NULL DEFAULT '',
		  created_at DATETIME NOT NULL,
		  completed_at DATETIME NULL`
	// upstream_channel (19.71): "<channel id>:<key fingerprint>" of the
	// channel that started the job, so a restart follows it there
	defer func() {
		if _, err := globals.ExecDb(db, `ALTER TABLE video_job ADD COLUMN upstream_channel VARCHAR(80) NOT NULL DEFAULT ''`); err != nil &&
			!strings.Contains(strings.ToLower(err.Error()), "duplicate column") {
			fmt.Println(err)
		}
	}()
	if globals.SqliteEngine {
		for _, stmt := range []string{
			`CREATE TABLE IF NOT EXISTS video_job (` + columns + `)`,
			`CREATE INDEX IF NOT EXISTS idx_video_job_user ON video_job (user_id, created_at)`,
			`CREATE INDEX IF NOT EXISTS idx_video_job_status ON video_job (status)`,
		} {
			if _, err := globals.ExecDb(db, stmt); err != nil {
				fmt.Println(err)
			}
		}
		return
	}
	if _, err := globals.ExecDb(db, `CREATE TABLE IF NOT EXISTS video_job (`+columns+`,
		  INDEX idx_video_job_user (user_id, created_at),
		  INDEX idx_video_job_status (status)
		)`); err != nil {
		fmt.Println(err)
	}
}

// CreateMemoryTables stores each user's memory notes (token_id 0 is the
// account memory, otherwise the sub-key that keeps its own) and the user's
// memory switches.
func CreateMemoryTables(db *sql.DB) {
	notes := `
		  id INT PRIMARY KEY AUTO_INCREMENT,
		  user_id INT NOT NULL,
		  token_id INT NOT NULL DEFAULT 0,
		  content VARCHAR(600) NOT NULL,
		  created_at DATETIME NOT NULL`
	settings := `CREATE TABLE IF NOT EXISTS user_memory_setting (
		  user_id INT NOT NULL PRIMARY KEY,
		  disabled BOOLEAN NOT NULL DEFAULT FALSE,
		  main_key BOOLEAN NOT NULL DEFAULT FALSE,
		  notice_seen BOOLEAN NOT NULL DEFAULT FALSE
		)`
	statements := []string{
		`CREATE TABLE IF NOT EXISTS user_memory (` + notes + `,
		  INDEX idx_user_memory_owner (user_id, token_id)
		)`,
		settings,
	}
	if globals.SqliteEngine {
		statements = []string{
			`CREATE TABLE IF NOT EXISTS user_memory (` + notes + `)`,
			`CREATE INDEX IF NOT EXISTS idx_user_memory_owner ON user_memory (user_id, token_id)`,
			settings,
		}
	}
	for _, stmt := range statements {
		if _, err := globals.ExecDb(db, stmt); err != nil {
			fmt.Println(err)
		}
	}
	// version 19.35: notes the AI saved by itself ("auto"), and the user's
	// switch for that (on unless turned off)
	for _, stmt := range []string{
		`ALTER TABLE user_memory ADD COLUMN source VARCHAR(16) NOT NULL DEFAULT ''`,
		`ALTER TABLE user_memory_setting ADD COLUMN auto_off BOOLEAN NOT NULL DEFAULT FALSE`,
		`ALTER TABLE user_memory_setting ADD COLUMN recall_on BOOLEAN NOT NULL DEFAULT FALSE`,
	} {
		if _, err := globals.ExecDb(db, stmt); err != nil && !strings.Contains(strings.ToLower(err.Error()), "duplicate column") {
			fmt.Println(err)
		}
	}
}

// CreateConversationSummaryTable stores, per website conversation, a
// summary of its older messages (the first `upto` messages; `covered` is a
// hash of them, so an edited history is noticed), added to requests once
// those messages no longer fit in the context window.
func CreateConversationSummaryTable(db *sql.DB) {
	if _, err := globals.ExecDb(db, `CREATE TABLE IF NOT EXISTS conversation_summary (
		  user_id INT NOT NULL,
		  conversation_id INT NOT NULL,
		  upto INT NOT NULL DEFAULT 0,
		  covered VARCHAR(64) NOT NULL DEFAULT '',
		  summary TEXT,
		  updated_at DATETIME NULL,
		  PRIMARY KEY (user_id, conversation_id)
		)`); err != nil {
		fmt.Println(err)
	}
}

// CreateConversationChunkTable stores the website exchanges of users who
// turned on "参考聊天记录": one row per question and answer, with its
// embedding (256 float32 values, little endian), so a new message can find
// related earlier conversations.
func CreateConversationChunkTable(db *sql.DB) {
	columns := `
		  id INT PRIMARY KEY AUTO_INCREMENT,
		  user_id INT NOT NULL,
		  conversation_id INT NOT NULL,
		  content TEXT,
		  embedding BLOB,
		  created_at DATETIME NOT NULL`
	statements := []string{`CREATE TABLE IF NOT EXISTS conversation_chunk (` + columns + `,
		  INDEX idx_chunk_user (user_id, id),
		  INDEX idx_chunk_conversation (user_id, conversation_id)
		)`}
	if globals.SqliteEngine {
		statements = []string{
			`CREATE TABLE IF NOT EXISTS conversation_chunk (` + columns + `)`,
			`CREATE INDEX IF NOT EXISTS idx_chunk_user ON conversation_chunk (user_id, id)`,
			`CREATE INDEX IF NOT EXISTS idx_chunk_conversation ON conversation_chunk (user_id, conversation_id)`,
		}
	}
	for _, stmt := range statements {
		if _, err := globals.ExecDb(db, stmt); err != nil {
			fmt.Println(err)
		}
	}
}

// CreateUserSavingTable stores account-level saving switches (package
// saving): long_cache_off turns off the hour-long cache after pauses.
func CreateUserSavingTable(db *sql.DB) {
	if _, err := globals.ExecDb(db, `CREATE TABLE IF NOT EXISTS user_saving (
		  user_id INT NOT NULL PRIMARY KEY,
		  long_cache_off BOOLEAN NOT NULL DEFAULT FALSE
		)`); err != nil {
		fmt.Println(err)
	}
}

// CreateKnowledgeTables stores each user's knowledge base ("我的知识库"):
// the documents and their chunks with embeddings (256 float32 values).
func CreateKnowledgeTables(db *sql.DB) {
	docs := `
		  id INT PRIMARY KEY AUTO_INCREMENT,
		  user_id INT NOT NULL,
		  name VARCHAR(255) NOT NULL,
		  chars INT NOT NULL DEFAULT 0,
		  chunks INT NOT NULL DEFAULT 0,
		  created_at DATETIME NOT NULL`
	chunks := `
		  id INT PRIMARY KEY AUTO_INCREMENT,
		  user_id INT NOT NULL,
		  doc_id INT NOT NULL,
		  content TEXT,
		  embedding BLOB`
	statements := []string{
		`CREATE TABLE IF NOT EXISTS knowledge_doc (` + docs + `, INDEX idx_knowledge_doc_user (user_id))`,
		`CREATE TABLE IF NOT EXISTS knowledge_chunk (` + chunks + `, INDEX idx_knowledge_chunk_user (user_id, doc_id))`,
	}
	if globals.SqliteEngine {
		statements = []string{
			`CREATE TABLE IF NOT EXISTS knowledge_doc (` + docs + `)`,
			`CREATE INDEX IF NOT EXISTS idx_knowledge_doc_user ON knowledge_doc (user_id)`,
			`CREATE TABLE IF NOT EXISTS knowledge_chunk (` + chunks + `)`,
			`CREATE INDEX IF NOT EXISTS idx_knowledge_chunk_user ON knowledge_chunk (user_id, doc_id)`,
		}
	}
	for _, stmt := range statements {
		if _, err := globals.ExecDb(db, stmt); err != nil {
			fmt.Println(err)
		}
	}
}

// CreateUserPlanTable stores each user's monthly card period (version
// 19.17): the plan points added in the period, the quota "used" value when
// it began (what was used since is read from it), when it ends, and the
// unused points taken back when it was settled.
func CreateUserPlanTable(db *sql.DB) {
	if _, err := globals.ExecDb(db, `CREATE TABLE IF NOT EXISTS user_plan (
		  user_id INT PRIMARY KEY,
		  plan_id VARCHAR(64) NOT NULL DEFAULT '',
		  plan_name VARCHAR(64) NOT NULL DEFAULT '',
		  points DECIMAL(24, 6) NOT NULL DEFAULT 0,
		  used_start DECIMAL(24, 6) NOT NULL DEFAULT 0,
		  started_at DATETIME NULL,
		  expires_at DATETIME NULL,
		  settled BOOLEAN NOT NULL DEFAULT FALSE,
		  taken_back DECIMAL(24, 6) NOT NULL DEFAULT 0,
		  updated_at DATETIME NULL
		)`); err != nil {
		fmt.Println(err)
	}
}

// CreateQuotaHoldTable: the points held by running requests (see
// auth/quota_hold.go), given back at startup when a run was cut off.
func CreateQuotaHoldTable(db *sql.DB) {
	if _, err := globals.ExecDb(db, `
		CREATE TABLE IF NOT EXISTS quota_hold (
		  id INT PRIMARY KEY AUTO_INCREMENT,
		  user_id INT NOT NULL,
		  token_id INT NOT NULL DEFAULT 0,
		  amount DECIMAL(24, 6) NOT NULL,
		  created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`); err != nil {
		fmt.Println(err)
	}
}

// CreateModerationLogTable: messages stopped by the content check (see
// manager/moderation.go), for the admin to look at.
// CreateUserSourceTable keeps where each new account came from (19.103):
// the ?from= tag of the link it came in by, or the site that sent it.
func CreateUserSourceTable(db *sql.DB) {
	if _, err := globals.ExecDb(db, `
		CREATE TABLE IF NOT EXISTS user_source (
		  user_id INT PRIMARY KEY,
		  source VARCHAR(80) NOT NULL,
		  referrer VARCHAR(80) NOT NULL DEFAULT '',
		  landing VARCHAR(120) NOT NULL DEFAULT '',
		  created_at DATETIME NOT NULL
		)`); err != nil {
		fmt.Println(err)
	}
	_, _ = globals.ExecDb(db, `CREATE INDEX idx_user_source_time ON user_source (created_at)`)
}

// CreateTestAccountTable lists the accounts the owner marked as tests
// (19.107): left out of the margin and sign-up source reports. The mark
// gives no rights.
func CreateTestAccountTable(db *sql.DB) {
	if _, err := globals.ExecDb(db, `
		CREATE TABLE IF NOT EXISTS test_account (
		  user_id INT PRIMARY KEY,
		  created_at VARCHAR(32) NOT NULL
		)`); err != nil {
		fmt.Println(err)
	}
}

func CreateModerationLogTable(db *sql.DB) {
	if _, err := globals.ExecDb(db, `
		CREATE TABLE IF NOT EXISTS moderation_log (
		  id INT PRIMARY KEY AUTO_INCREMENT,
		  user_id INT NOT NULL,
		  source VARCHAR(16) NOT NULL,
		  model VARCHAR(255) NOT NULL DEFAULT '',
		  categories VARCHAR(255) NOT NULL,
		  excerpt TEXT,
		  created_at DATETIME NOT NULL
		)`); err != nil {
		fmt.Println(err)
	}
	_, _ = globals.ExecDb(db, `CREATE INDEX idx_moderation_user ON moderation_log (user_id, created_at)`)
}
