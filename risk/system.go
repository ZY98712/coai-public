package risk

import (
	"chat/globals"
	"chat/monitor"
	"chat/utils"
	"database/sql"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// System alerts (19.61): problems of the site itself rather than of an
// account, recorded with user_id 0 and shown as "系统" in the admin panel:
// a provider keeps failing, a provider account ran out of balance, orders
// cannot be created at the payment provider, payment notifications are
// rejected (paid orders would not be credited), the disk is almost full.
const (
	KindUpstream      = "upstream"       // a channel keeps failing
	KindUpstreamQuota = "upstream_quota" // a provider account ran out of balance or quota
	KindPayDown       = "pay_down"       // the payment provider refuses to create orders
	KindPayNotify     = "pay_notify"     // payment notifications are rejected
	KindDisk          = "disk"           // the disk is almost full
	KindBackup        = "backup"         // the daily backup failed or stopped
	KindModeration    = "moderation"     // the content check keeps failing (19.98)
)

func init() {
	kindNames[KindUpstream] = "上游渠道连续出错"
	kindNames[KindUpstreamQuota] = "上游账户余额或额度用完"
	kindNames[KindPayDown] = "支付平台下单失败"
	kindNames[KindPayNotify] = "支付到账通知被拒"
	kindNames[KindDisk] = "服务器磁盘快满了"
	kindNames[KindBackup] = "自动备份失败"
	kindNames[KindModeration] = "内容检查连续失败"
}

// systemRepeat: the same system alert (kind and subject) at most once in 6
// hours.
const systemRepeat = 6 * time.Hour

var (
	systemMu   sync.Mutex
	systemLast = map[string]time.Time{}
)

// SystemAlert records a system alert and emails the root account when that
// is on. subject tells apart alerts of the same kind (the channel name, the
// payment provider).
func SystemAlert(db *sql.DB, kind, subject, detail string) {
	if db == nil {
		return
	}
	key := kind + "\x00" + subject
	systemMu.Lock()
	if at, ok := systemLast[key]; ok && time.Since(at) < systemRepeat {
		systemMu.Unlock()
		return
	}
	systemLast[key] = time.Now()
	systemMu.Unlock()

	if _, err := globals.ExecDb(db, `INSERT INTO risk_alert (kind, user_id, detail, seen, created_at) VALUES (?, ?, ?, ?, ?)`,
		kind, 0, utils.Extract(detail, 480, "..."), false, now()); err != nil {
		globals.Warn(fmt.Sprintf("[risk] cannot record a system alert: %s", err.Error()))
		return
	}
	globals.Warn(fmt.Sprintf("[risk] system %s: %s", kind, detail))
	if *Current().AlertMail {
		go mailRoot(db, kind, "系统", detail)
	}
}

// notify rejections per payment provider in the last 10 minutes
var (
	notifyMu       sync.Mutex
	notifyRejected = map[string][]time.Time{}
)

// NotifyRejected counts payment notifications the site rejected; three from
// the same provider in 10 minutes raise an alert (wrong keys would leave
// paid orders without points; it can also be forged requests).
func NotifyRejected(db *sql.DB, provider, reason string) {
	at := time.Now()
	notifyMu.Lock()
	list := notifyRejected[provider]
	kept := list[:0]
	for _, t := range list {
		if at.Sub(t) < 10*time.Minute {
			kept = append(kept, t)
		}
	}
	kept = append(kept, at)
	notifyRejected[provider] = kept
	n := len(kept)
	notifyMu.Unlock()
	if n >= 3 {
		SystemAlert(db, KindPayNotify, provider, fmt.Sprintf(
			"10 分钟内 %d 次拒收 %s 的到账通知，最近一次：%s。如果是支付密钥配置不对，用户付了钱会不到账，请到后台“支付”检查配置，并在订单列表里对未到账的订单点“重新查询”", n, provider, reason))
	}
}

// RunSystemWatch checks the site every minute.
func RunSystemWatch(db *sql.DB) {
	if db == nil {
		return
	}
	time.Sleep(time.Minute)
	for i := 0; ; i++ {
		monitor.Flush(db) // the hourly counts of the 线路状态 page (19.80)
		if i%1440 == 0 {
			monitor.Cleanup(db)
		}
		checkUpstream(db)
		checkFailedOrders(db, time.Now())
		if i%10 == 0 {
			checkDisk(db)
			checkBackup(db, time.Now())
		}
		time.Sleep(time.Minute)
	}
}

func checkUpstream(db *sql.DB) {
	for channel, msg := range monitor.TakeQuotaErrors() {
		SystemAlert(db, KindUpstreamQuota, channel, fmt.Sprintf(
			"渠道“%s”报告账户余额或额度不足：%s。请到该服务商充值或调高额度；有备用渠道时请求会自动换过去", channel, msg))
	}
	for _, p := range monitor.ChannelProblems() {
		SystemAlert(db, KindUpstream, p.Channel, fmt.Sprintf(
			"渠道“%s”最近 10 分钟 %d 次请求失败 %d 次，最近一次错误：%s", p.Channel, p.Total, p.Failed, p.Last))
	}
}

func checkFailedOrders(db *sql.DB, at time.Time) {
	since := at.Add(-10 * time.Minute).Format("2006-01-02 15:04:05")
	var n int
	if err := globals.QueryRowDb(db, `SELECT COUNT(*) FROM payment_order WHERE state = 'failed' AND created_at >= ?`, since).Scan(&n); err != nil || n < 3 {
		return
	}
	var reason sql.NullString
	_ = globals.QueryRowDb(db, `SELECT refund_note FROM payment_order WHERE state = 'failed' ORDER BY created_at DESC LIMIT 1`).Scan(&reason)
	SystemAlert(db, KindPayDown, "", fmt.Sprintf(
		"10 分钟内 %d 笔订单在支付平台下单失败（用户看到“这个支付方式暂时不可用”），最近一次：%s", n, strings.TrimSpace(reason.String)))
}

// diskPaths: where the site writes (uploaded files, logs, the program).
var diskPaths = []string{"storage", "logs", "."}

func checkDisk(db *sql.DB) {
	for _, path := range diskPaths {
		free, total, ok := diskSpace(path)
		if !ok || total == 0 {
			continue
		}
		if free < 2<<30 || free*10 < total {
			SystemAlert(db, KindDisk, "", fmt.Sprintf(
				"服务器磁盘只剩 %.1f GB（共 %.1f GB，%s）。磁盘满了数据库和对话会存不进去，请清理旧容器、旧镜像（docker system prune）或扩容",
				float64(free)/(1<<30), float64(total)/(1<<30), path))
			return
		}
	}
}

// backupStatusFile is written by the daily backup script on the server
// (scripts/coai-backup.sh): "ok|fail <unix time> <note>". No file: backups
// were not set up, nothing to say.
var backupStatusFile = "config/backup-status"

func checkBackup(db *sql.DB, at time.Time) {
	data, err := os.ReadFile(backupStatusFile)
	if err != nil {
		return
	}
	fields := strings.SplitN(strings.TrimSpace(string(data)), " ", 3)
	if len(fields) < 2 {
		return
	}
	unix, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil {
		return
	}
	when := time.Unix(unix, 0)
	note := ""
	if len(fields) == 3 {
		note = fields[2]
	}
	switch {
	case fields[0] == "fail":
		SystemAlert(db, KindBackup, when.Format("2006-01-02 15:04"), fmt.Sprintf(
			"%s 的自动备份失败：%s。请在服务器上运行 sudo coai-backup 查看原因", when.Format("2006-01-02 15:04"), note))
	case at.Sub(when) > 36*time.Hour:
		SystemAlert(db, KindBackup, "stale", fmt.Sprintf(
			"自动备份已经 %.0f 小时没有成功运行（上次成功：%s）。请检查服务器上的定时任务（/etc/cron.d/coai-backup）", at.Sub(when).Hours(), when.Format("2006-01-02 15:04")))
	}
}
