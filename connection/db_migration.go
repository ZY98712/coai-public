package connection

import (
	"chat/globals"
	"database/sql"
	"strings"
)

func validSqlError(err error) bool {
	if err == nil {
		return false
	}

	content := err.Error()

	// Error 1060: Duplicate column name
	// Error 1050: Table already exists
	// SQLite reports the same cases as "duplicate column name" and
	// "already exists".

	return !(strings.Contains(content, "Error 1060") || strings.Contains(content, "Error 1050") ||
		strings.Contains(content, "duplicate column name") || strings.Contains(content, "already exists"))
}

func checkSqlError(_ sql.Result, err error) error {
	if validSqlError(err) {
		return err
	}

	return nil
}

func execSql(db *sql.DB, sql string, args ...interface{}) error {
	return checkSqlError(globals.ExecDb(db, sql, args...))
}

// doMigration runs the schema migrations. The api_token migration runs even
// when an older step fails, because sub-key lookups need its column.
func doMigration(db *sql.DB) error {
	var err error
	if globals.SqliteEngine {
		err = doSqliteMigration(db)
	} else {
		err = doMysqlMigration(db)
	}
	if tokenErr := migrateApiToken(db); tokenErr != nil && err == nil {
		err = tokenErr
	}
	return err
}

func doMysqlMigration(db *sql.DB) error {

	// v3.10 migration

	// update `quota`, `used` field in `quota` table
	// migrate `DECIMAL(16, 4)` to `DECIMAL(24, 6)`

	if err := execSql(db, `
		ALTER TABLE quota
		MODIFY COLUMN quota DECIMAL(24, 6),
		MODIFY COLUMN used DECIMAL(24, 6);
	`); err != nil {
		return err
	}

	// add new field `is_banned` in `auth` table
	if err := execSql(db, `
		ALTER TABLE auth
		ADD COLUMN is_banned BOOLEAN DEFAULT FALSE;
	`); err != nil {
		return err
	}

	// add new field `task_id` in `conversation` table to store task id (e.g., video job id)
	if err := execSql(db, `
		ALTER TABLE conversation
		ADD COLUMN task_id VARCHAR(255) NULL;
	`); err != nil {
		return err
	}

	return nil
}

// migrateApiToken adds the columns that api_token tables created by older
// versions lack: the per-key rate limit (requests per minute, 0 means no
// limit), the memory mode (0 off, 1 account memory, 2 own memory) and the
// billing note switch, and the knowledge base switch.
func migrateApiToken(db *sql.DB) error {
	err := execSql(db, `
		ALTER TABLE api_token
		ADD COLUMN rate_limit INT NOT NULL DEFAULT 0;
	`)
	if memErr := execSql(db, `
		ALTER TABLE api_token
		ADD COLUMN memory_mode INT NOT NULL DEFAULT 0;
	`); memErr != nil && err == nil {
		err = memErr
	}
	if noteErr := execSql(db, `
		ALTER TABLE api_token
		ADD COLUMN billing_note BOOLEAN NOT NULL DEFAULT FALSE;
	`); noteErr != nil && err == nil {
		err = noteErr
	}
	if kbErr := execSql(db, `
		ALTER TABLE api_token
		ADD COLUMN knowledge BOOLEAN NOT NULL DEFAULT FALSE;
	`); kbErr != nil && err == nil {
		err = kbErr
	}
	return err
}

func doSqliteMigration(db *sql.DB) error {
	// v3.10 added sqlite support, no migration needed before this version

	// v4 migration
	// add new field `task_id` in `conversation` table to store task id (e.g., video job id)
	if err := execSql(db, `
		ALTER TABLE conversation
		ADD COLUMN task_id VARCHAR(255) NULL;
	`); err != nil {
		return err
	}

	return nil
}
