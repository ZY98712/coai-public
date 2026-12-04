package connection

import (
	"chat/globals"
	"database/sql"
	"time"

	"github.com/go-redis/redis/v8"
)

var tick time.Duration = 5 * time.Second // tick every 5 second

// MysqlWorker watches the database and logs when it stops and starts
// answering. database/sql reconnects by itself and requests keep the pool
// made at startup, so no new pool is made (19.71: one was made on every
// failed ping, never closed, running every table creation again, while
// requests went on using the first). When the database did not answer at
// startup, the tables are created once it does.
func MysqlWorker(db *sql.DB) {
	if db == nil {
		return
	}
	go func() {
		down := !tablesReady
		for {
			time.Sleep(tick)
			err := db.Ping()
			switch {
			case err != nil && !down:
				down = true
				globals.Warn("[connection] the database is not answering: " + err.Error())
			case err == nil && down:
				down = false
				globals.Info("[connection] the database is answering again")
				if !tablesReady {
					createTables(db)
					tablesReady = true
				}
			}
		}
	}()
}

func pingRedis(client *redis.Client) error {
	if _, err := client.Ping(client.Context()).Result(); err != nil {
		return err
	}
	return nil
}

// RedisWorker watches Redis and logs when it stops and starts answering;
// the client reconnects by itself (19.71: a new client was made every 5
// seconds while Redis was down, each left running).
func RedisWorker(cache *redis.Client) {
	if cache == nil {
		return
	}
	go func() {
		down := false
		for {
			time.Sleep(tick)
			err := pingRedis(cache)
			switch {
			case err != nil && !down:
				down = true
				globals.Warn("[connection] redis is not answering: " + err.Error())
			case err == nil && down:
				down = false
				globals.Info("[connection] redis is answering again")
			}
		}
	}()
}
