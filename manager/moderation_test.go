package manager

import (
	"chat/connection"
	"chat/globals"
	"container/list"
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/viper"
)

func fakeModeration(t *testing.T, result map[string]bool, err error) *int {
	t.Helper()
	calls := 0
	old := moderationCall
	moderationCall = func(ctx context.Context, text, image string) (map[string]bool, error) {
		calls++
		return result, err
	}
	t.Cleanup(func() { moderationCall = old })
	moderationSeen = &moderationCache{order: list.New(), items: map[string]*list.Element{}}
	return &calls
}

func TestContentCheck(t *testing.T) {
	calls := fakeModeration(t, map[string]bool{"sexual/minors": true, "violence": true}, nil)
	v := checkContent("某条违规的话", "")
	if !v.Blocked || len(v.Categories) != 1 || v.Categories[0] != "sexual/minors" || !strings.Contains(v.Reason(), "涉及未成年人的性内容") {
		t.Fatalf("blocked: %+v %s", v, v.Reason())
	}
	if checkContent("某条违规的话", ""); *calls != 1 {
		t.Fatal("the same message is not checked twice")
	}

	fakeModeration(t, map[string]bool{"violence": true, "self-harm": true}, nil)
	if checkContent("小说里的打斗场面", "").Blocked {
		t.Fatal("violence in a story and self-harm questions go through")
	}

	fakeModeration(t, nil, errors.New("timeout"))
	if checkContent("任何内容", "").Blocked {
		t.Fatal("a failed check lets the message through")
	}

	calls = fakeModeration(t, map[string]bool{"sexual": true}, nil)
	viper.Set("moderation.disabled", true)
	if checkContent("任何内容", "").Blocked || *calls != 0 {
		t.Fatal("turned off in config.yaml")
	}
	viper.Set("moderation.disabled", false)
	if checkContent("", "").Blocked || *calls != 0 {
		t.Fatal("nothing to check")
	}
	long := strings.Repeat("字", moderationMaxRunes+500)
	var sent string
	moderationCall = func(ctx context.Context, text, image string) (map[string]bool, error) { sent = text; return nil, nil }
	checkContent(long, "")
	if len([]rune(sent)) != moderationMaxRunes {
		t.Fatalf("a long message is checked by its start: %d", len([]rune(sent)))
	}
}

func TestStoppedMessagesAreRecorded(t *testing.T) {
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "mod.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	connection.CreateModerationLogTable(db)
	recordBlocked(db, 7, "api", "claude-sonnet-5-5", strings.Repeat("长", 400), moderationVerdict{Blocked: true, Categories: []string{"illicit", "sexual"}})
	var user int64
	var source, categories, excerpt string
	if err := db.QueryRow(`SELECT user_id, source, categories, excerpt FROM moderation_log`).Scan(&user, &source, &categories, &excerpt); err != nil {
		t.Fatal(err)
	}
	if user != 7 || source != "api" || categories != "illicit,sexual" || len([]rune(excerpt)) != 300 {
		t.Fatalf("%d %s %s %d", user, source, categories, len([]rune(excerpt)))
	}
}
