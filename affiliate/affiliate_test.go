package affiliate

import (
	"chat/auth"
	"chat/connection"
	"chat/gift"
	"chat/globals"
	"database/sql"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"github.com/spf13/viper"
)

const (
	alice = int64(2) // inviter, later an agent
	bob   = int64(3) // invited by alice
	carol = int64(4) // no inviter
)

func newDB(t *testing.T) *sql.DB {
	t.Helper()
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })

	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "aff.db")+"?_busy_timeout=5000")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	connection.CreateUserTable(db) // creates root as id 1
	connection.CreateQuotaTable(db)
	connection.CreateRedeemTable(db)
	connection.CreateAffiliateTables(db)
	connection.CreateUserPlanTable(db)
	gift.CreateTable(db)
	for _, stmt := range []string{
		`INSERT INTO auth (id, username, password, email, bind_id, token) VALUES (2, 'alice', 'h', 'a@x.com', 2, 'ta'), (3, 'bob', 'h', 'b@x.com', 3, 'tb'), (4, 'carol', 'h', 'c@x.com', 4, 'tc')`,
		`INSERT INTO quota (user_id, quota, used) VALUES (2, 1000, 0), (3, 0, 0), (4, 0, 0)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	setConfig(t, Config{Enabled: true, CommissionRate: 0.1, WithdrawEnabled: true, MinWithdraw: 10})
	return db
}

func setConfig(t *testing.T, c Config) {
	t.Helper()
	// Store the struct, as SaveConfig does after an admin edit (until the
	// next restart re-reads the YAML as a map).
	viper.Set("affiliate", c)
	t.Cleanup(func() { viper.Set("affiliate", nil) })
}

func quotaOf(t *testing.T, db *sql.DB, user int64) float64 {
	t.Helper()
	var q float64
	if err := db.QueryRow(`SELECT quota FROM quota WHERE user_id = ?`, user).Scan(&q); err != nil {
		t.Fatal(err)
	}
	return q
}

func balanceOf(t *testing.T, db *sql.DB, user int64) (balance, total int64) {
	t.Helper()
	if err := db.QueryRow(`SELECT balance, total FROM affiliate_user WHERE user_id = ?`, user).Scan(&balance, &total); err != nil {
		t.Fatal(err)
	}
	return
}

func pay(t *testing.T, db *sql.DB, invitee int64, orderID string, fen int64) {
	t.Helper()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := CreditCommissionTx(tx, invitee, orderID, fen, false, time.Now()); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func bindBobToAlice(t *testing.T, db *sql.DB) string {
	t.Helper()
	code, err := auth.EnsureAffiliateUser(db, alice)
	if err != nil || len(code) != 8 {
		t.Fatalf("invite code: %q %v", code, err)
	}
	if err := auth.BindInviter(db, bob, code); err != nil {
		t.Fatal(err)
	}
	return code
}

func TestBindingRules(t *testing.T) {
	db := newDB(t)
	code := bindBobToAlice(t, db)

	if err := auth.BindInviter(db, bob, code); err != auth.ErrInviterBound {
		t.Fatalf("second binding: %v", err)
	}
	if err := auth.BindInviter(db, alice, code); err != auth.ErrInviteSelf {
		t.Fatalf("own code: %v", err)
	}
	bobCode, _ := auth.EnsureAffiliateUser(db, bob)
	if err := auth.BindInviter(db, alice, bobCode); err == nil {
		t.Fatal("binding to someone you invited must fail")
	}
	if err := auth.BindInviter(db, carol, "nosuchcd"); err != auth.ErrInviteCodeInvalid {
		t.Fatalf("unknown code: %v", err)
	}
	if err := auth.BindInviter(db, carol, "  "+code+"  "); err != nil {
		t.Fatalf("codes are trimmed: %v", err)
	}

	// Existing accounts may bind only when the admin allows it.
	db2 := newDB(t)
	code2, _ := auth.EnsureAffiliateUser(db2, alice)
	if err := Bind(db2, carol, code2); err == nil {
		t.Fatal("binding an existing account must need allow_existing_bind")
	}
	setConfig(t, Config{Enabled: true, CommissionRate: 0.1, AllowExistingBind: true})
	if err := Bind(db2, carol, code2); err != nil {
		t.Fatal(err)
	}
	setConfig(t, Config{Enabled: false})
	if err := auth.BindInviter(db2, bob, code2); err != auth.ErrAffiliateDisabled {
		t.Fatalf("disabled program: %v", err)
	}
}

func TestCommissionPaidOncePerOrder(t *testing.T) {
	db := newDB(t)
	bindBobToAlice(t, db)

	pay(t, db, bob, "ZM001", 10000)   // ¥100 -> ¥10 rebate
	pay(t, db, bob, "ZM001", 10000)   // same order again
	pay(t, db, carol, "ZM002", 10000) // no inviter
	pay(t, db, bob, "ZM003", 15)      // ¥0.15 -> 1.5 fen, rounded down to 1
	if b, total := balanceOf(t, db, alice); b != 1001 || total != 1001 {
		t.Fatalf("rebates: balance %d total %d", b, total)
	}
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM affiliate_commission`).Scan(&n)
	if n != 2 {
		t.Fatalf("commission rows: %d", n)
	}

	setConfig(t, Config{Enabled: false, CommissionRate: 0.1})
	pay(t, db, bob, "ZM004", 10000)
	if b, _ := balanceOf(t, db, alice); b != 1001 {
		t.Fatal("no rebates while the program is disabled")
	}

	list, total, err := ListCommissions(db, alice, 0)
	if err != nil || total != 2 || list[0].Invitee != "b***b" || list[1].Commission != 1000 {
		t.Fatalf("records: %+v %d %v", list, total, err)
	}
}

// matured makes the rebates paid so far 8 days old (usable).
func matured(t *testing.T, db *sql.DB) {
	t.Helper()
	old := time.Now().AddDate(0, 0, -(MaturingDays + 1)).Format(timeLayout)
	if _, err := db.Exec(`UPDATE affiliate_commission SET created_at = ?`, old); err != nil {
		t.Fatal(err)
	}
}

func TestRebatesMatureForSevenDays(t *testing.T) {
	db := newDB(t)
	bindBobToAlice(t, db)
	pay(t, db, bob, "ZM001", 30000) // 3000 fen
	if _, err := Convert(db, alice, 500); err != ErrMaturing {
		t.Fatalf("a rebate of today: %v", err)
	}
	if info, _ := GetInfo(db, alice); info.Maturing != 3000 || info.Balance != 3000 {
		t.Fatalf("info: %+v", info)
	}
	matured(t, db)
	pay(t, db, bob, "ZM002", 10000) // 1000 fen, new
	if info, _ := GetInfo(db, alice); info.Maturing != 1000 || info.Balance != 4000 {
		t.Fatalf("info: %+v", info)
	}
	if _, err := Convert(db, alice, 3000); err != nil {
		t.Fatal("the matured part can be used", err)
	}
	if _, err := Convert(db, alice, 500); err != ErrMaturing {
		t.Fatalf("the new rebate waits: %v", err)
	}
	if _, err := Convert(db, alice, 5000); err != ErrBalance {
		t.Fatalf("more than the balance: %v", err)
	}
}

func TestConvertAndWithdraw(t *testing.T) {
	db := newDB(t)
	bindBobToAlice(t, db)
	pay(t, db, bob, "ZM001", 30000) // ¥30 rebate = 3000 fen
	matured(t, db)

	points, err := Convert(db, alice, 500) // ¥5 -> 50 points
	if err != nil || points != 50 || quotaOf(t, db, alice) != 1050 {
		t.Fatalf("convert: %v %v %v", points, err, quotaOf(t, db, alice))
	}
	// the converted commission is points nobody paid for (margin report, 19.68)
	var kind string
	var given float64
	if err := db.QueryRow(`SELECT kind, points FROM quota_gift WHERE user_id = ?`, alice).Scan(&kind, &given); err != nil || kind != gift.Commission || given != 50 {
		t.Fatalf("commission gift row: %q %v %v", kind, given, err)
	}
	if _, err := Convert(db, alice, 100000); err != ErrBalance {
		t.Fatalf("convert more than the balance: %v", err)
	}

	if _, err := RequestWithdraw(db, alice, 500, "支付宝 a@x.com 张三"); err == nil {
		t.Fatal("below the minimum withdrawal must fail")
	}
	if _, err := RequestWithdraw(db, alice, 1000, "  "); err != ErrAccountRequired {
		t.Fatalf("account required: %v", err)
	}
	w1, err := RequestWithdraw(db, alice, 1000, "支付宝 a@x.com 张三")
	if err != nil {
		t.Fatal(err)
	}
	w2, err := RequestWithdraw(db, alice, 1500, "微信 alice")
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := balanceOf(t, db, alice); b != 0 {
		t.Fatalf("withdrawals hold the balance: %d", b)
	}
	info, _ := GetInfo(db, alice)
	if info.Pending != 2500 || info.Referrals != 1 || info.Total != 3000 || info.Converted != 500 {
		t.Fatalf("info: %+v", info)
	}

	if err := ProcessWithdrawal(db, w1.Id, true, "已转账"); err != nil {
		t.Fatal(err)
	}
	if err := ProcessWithdrawal(db, w1.Id, false, ""); err != ErrAlreadyHandled {
		t.Fatalf("processing twice: %v", err)
	}
	if err := ProcessWithdrawal(db, w2.Id, false, "账号有误"); err != nil {
		t.Fatal(err)
	}
	info, _ = GetInfo(db, alice)
	if info.Balance != 1500 || info.Withdrawn != 1000 || info.Pending != 0 {
		t.Fatalf("after review: %+v", info)
	}
	list, _, _ := ListWithdrawals(db, "", 0)
	if len(list) != 2 || list[0].State != StateRejected || list[0].Username != "alice" || list[1].State != StatePaid {
		t.Fatalf("admin list: %+v", list)
	}

	setConfig(t, Config{Enabled: true, CommissionRate: 0.1, WithdrawEnabled: false})
	if _, err := RequestWithdraw(db, alice, 1000, "x"); err != ErrWithdrawOff {
		t.Fatalf("withdrawals off: %v", err)
	}
}

func TestConcurrentConvertsSpendOnce(t *testing.T) {
	db := newDB(t)
	bindBobToAlice(t, db)
	pay(t, db, bob, "ZM001", 10000) // 1000 fen
	matured(t, db)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = Convert(db, alice, 1000) }()
	}
	wg.Wait()
	if b, _ := balanceOf(t, db, alice); b != 0 || quotaOf(t, db, alice) != 1100 {
		t.Fatalf("balance %d quota %v: the rebate must be converted once", b, quotaOf(t, db, alice))
	}
}

func TestAgentCodes(t *testing.T) {
	db := newDB(t)
	if _, _, err := GenerateCodes(db, alice, 1, 100); err != ErrNotAgent {
		t.Fatalf("non-agent: %v", err)
	}
	if err := SaveAgent(db, "alice", 1.5, true, ""); err == nil {
		t.Fatal("discount above 1 must be refused")
	}
	if err := SaveAgent(db, "alice", 0.8, true, "批发商"); err != nil {
		t.Fatal(err)
	}

	codes, cost, err := GenerateCodes(db, alice, 5, 100) // 5 x 100 points at 0.8 = 400
	if err != nil || len(codes) != 5 || cost != 400 || quotaOf(t, db, alice) != 600 {
		t.Fatalf("generate: %d codes cost %v err %v quota %v", len(codes), cost, err, quotaOf(t, db, alice))
	}
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM redeem WHERE quota = 100 AND used = FALSE`).Scan(&n)
	if n != 5 {
		t.Fatalf("redeem rows: %d", n)
	}
	if _, _, err := GenerateCodes(db, alice, 10, 100); err == nil {
		t.Fatal("not enough points must fail")
	}
	_ = db.QueryRow(`SELECT COUNT(*) FROM redeem`).Scan(&n)
	if n != 5 || quotaOf(t, db, alice) != 600 {
		t.Fatal("a failed batch must create no codes and charge nothing")
	}
	for _, bad := range [][2]float64{{0, 100}, {101, 1}, {1, 0.5}, {1, 100.5}, {1, 200000}} {
		if _, _, err := GenerateCodes(db, alice, int(bad[0]), bad[1]); err == nil {
			t.Fatalf("count %v quota %v must be refused", bad[0], bad[1])
		}
	}

	if _, err := db.Exec(`UPDATE redeem SET used = TRUE WHERE code = ?`, codes[0]); err != nil {
		t.Fatal(err)
	}
	unused, total, _ := ListAgentCodes(db, alice, "unused", 0)
	if total != 4 || len(unused) != 4 {
		t.Fatalf("unused codes: %d", total)
	}
	agents, _ := ListAgents(db)
	if len(agents) != 1 || agents[0].Username != "alice" || agents[0].Codes != 5 || agents[0].UsedCodes != 1 || agents[0].Spent != 400 {
		t.Fatalf("agent stats: %+v", agents)
	}

	if err := SaveAgent(db, "alice", 0.8, false, ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := GenerateCodes(db, alice, 1, 10); err == nil {
		t.Fatal("a disabled agent cannot generate codes")
	}
}

func TestParseYuan(t *testing.T) {
	for in, want := range map[string]int64{"10": 1000, "0.5": 50, "12.34": 1234} {
		if got, err := parseYuan(in); err != nil || got != want {
			t.Errorf("%s: %d %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "-1", "1.234", "x", "99999999999"} {
		if _, err := parseYuan(bad); err == nil {
			t.Errorf("%q must fail", bad)
		}
	}
}

// The switch must work both as saved by the admin (a struct in viper) and as
// read from config.yaml after a restart (a map).
func TestBindSeesConfigInBothForms(t *testing.T) {
	for name, value := range map[string]interface{}{
		"struct": Config{Enabled: true, CommissionRate: 0.1},
		"map":    map[string]interface{}{"enabled": true, "commissionrate": 0.1},
	} {
		t.Run(name, func(t *testing.T) {
			db := newDB(t)
			viper.Set("affiliate", value)
			if !GetConfig().Enabled {
				t.Fatal("GetConfig does not see the switch")
			}
			code, err := auth.EnsureAffiliateUser(db, 1)
			if err != nil {
				t.Fatal(err)
			}
			if err := auth.BindInviter(db, 2, code); err != nil {
				t.Fatalf("bind failed: %v", err)
			}
		})
	}
}

// Points still on a monthly card can't buy agent codes (they are cheaper
// than top-ups and would stop expiring); the rest of the balance can.
func TestAgentCodesSkipMonthlyCardPoints(t *testing.T) {
	db := newDB(t)
	if err := SaveAgent(db, "alice", 0.8, true, ""); err != nil {
		t.Fatal(err)
	}
	// alice: 1000 points, of which a 300 point card with 50 used since it began
	for _, stmt := range []string{
		`UPDATE quota SET used = 50 WHERE user_id = 2`,
		`INSERT INTO user_plan (user_id, plan_id, plan_name, points, used_start, started_at, expires_at, settled, taken_back, updated_at)
			VALUES (2, 'month-std', '标准月卡', 300, 0, '2026-11-01 00:00:00', '2026-12-01 00:00:00', FALSE, 0, '2026-11-01 00:00:00')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	if got := LockedPlanPoints(db, alice); got != 250 {
		t.Fatalf("locked: %v", got)
	}
	// 1000 x 0.8 = 800 points, but only 1000 - 250 = 750 may be spent
	if _, _, err := GenerateCodes(db, alice, 1, 1000); err == nil || !strings.Contains(err.Error(), "点卡") {
		t.Fatalf("card points must not buy codes: %v", err)
	}
	if q := quotaOf(t, db, alice); q != 1000 {
		t.Fatalf("balance changed on a refused batch: %v", q)
	}
	if _, cost, err := GenerateCodes(db, alice, 1, 900); err != nil || cost != 720 {
		t.Fatalf("750 free points buy 900 x 0.8: %v %v", cost, err)
	}
	// once the period is settled nothing is locked
	if _, err := db.Exec(`UPDATE user_plan SET settled = TRUE WHERE user_id = 2`); err != nil {
		t.Fatal(err)
	}
	if got := LockedPlanPoints(db, alice); got != 0 {
		t.Fatalf("locked after settle: %v", got)
	}
}

// 19.71 (the owner's choice): a reversed rebate is covered only by points
// bought with money, not by monthly-card points that expire anyway.
func TestShortfallNotCoveredByCardPoints(t *testing.T) {
	db := newDB(t)
	// alice owes 5 yuan of rebate; 260 points, of which 250 are an unused card
	for _, stmt := range []string{
		`INSERT INTO affiliate_user (user_id, invite_code, balance, created_at) VALUES (2, 'ALICE1', -500, '2026-11-01 00:00:00')`,
		`UPDATE quota SET quota = 260, used = 50 WHERE user_id = 2`,
		`INSERT INTO user_plan (user_id, plan_id, plan_name, points, used_start, started_at, expires_at, settled, taken_back, updated_at)
			VALUES (2, 'month-std', '标准月卡', 300, 0, '2026-11-01 00:00:00', '2099-12-01 00:00:00', FALSE, 0, '2026-11-01 00:00:00')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := coverShortfallTx(tx, alice, 500, "ZMTEST"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	// only the 10 points bought with money cover 1 yuan; 4 yuan stay owed
	if q := quotaOf(t, db, alice); q != 250 {
		t.Fatalf("points left %v, want 250 (the card)", q)
	}
	if b, _ := balanceOf(t, db, alice); b != -400 {
		t.Fatalf("rebate balance %v, want -400", b)
	}
}
