package manager

import (
	"chat/auth"
	"chat/connection"
	"chat/globals"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

func newJobTestDB(t *testing.T) *sql.DB {
	t.Helper()
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "jobs.db")+"?_busy_timeout=5000")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	connection.CreateVideoJobTable(db)
	for _, stmt := range []string{
		`CREATE TABLE quota (id INTEGER PRIMARY KEY, user_id INTEGER UNIQUE, quota DECIMAL(24, 6), used DECIMAL(24, 6))`,
		`INSERT INTO quota (user_id, quota, used) VALUES (7, 100, 0)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func TestVideoJobStorage(t *testing.T) {
	db := newJobTestDB(t)
	j := &videoJob{ID: newVideoJobID(), UserID: 7, TokenID: 3, Model: "grok-imagine-video-1.5-lite", Prompt: "a cat",
		Seconds: 6, Resolution: "720p", Aspect: "16:9", Reserved: 16.848, CreatedAt: time.Now()}
	if len(j.ID) != len("video_")+24 {
		t.Fatalf("job id: %s", j.ID)
	}
	if err := insertVideoJob(db, j); err != nil {
		t.Fatal(err)
	}
	updateVideoJob(db, j.ID, `status = ?, progress = ?, upstream_id = ?`, videoInProgress, 40, "req-1")
	got, err := getVideoJob(db, j.ID, 7)
	if err != nil || got.Status != videoInProgress || got.Progress != 40 || got.UpstreamID != "req-1" || got.Reserved < 16.84 {
		t.Fatalf("stored job: %v %+v", err, got)
	}
	if _, err := getVideoJob(db, j.ID, 8); err == nil {
		t.Fatal("another user must not see the job")
	}
	finishVideoJob(db, got, videoCompleted, 17.784, "")
	got, _ = getVideoJob(db, j.ID, 7)
	if got.Status != videoCompleted || got.Progress != 100 || got.CompletedAt == nil || got.Quota < 17.78 {
		t.Fatalf("finished job: %+v", got)
	}
}

// A job that never reached the upstream before a restart returns its hold.
func TestResumeReturnsHoldOfUnstartedJobs(t *testing.T) {
	db := newJobTestDB(t)
	r, err := (&auth.User{ID: 7}).ReserveQuotaWithToken(db, 20, 0)
	if err != nil || r == nil {
		t.Fatal(err)
	}
	j := &videoJob{ID: newVideoJobID(), UserID: 7, Model: "grok-imagine-video", Prompt: "x", Seconds: 6,
		Resolution: "720p", Aspect: "16:9", Reserved: r.Amount(), CreatedAt: time.Now()}
	if err := insertVideoJob(db, j); err != nil {
		t.Fatal(err)
	}
	ResumeVideoJobs(db, nil)

	var quota float64
	if err := db.QueryRow(`SELECT quota FROM quota WHERE user_id = 7`).Scan(&quota); err != nil || quota < 99.99 {
		t.Fatalf("hold not returned: %v %v", quota, err)
	}
	got, _ := getVideoJob(db, j.ID, 7)
	if got.Status != videoFailed || got.Error == "" {
		t.Fatalf("job after restart: %+v", got)
	}
}
