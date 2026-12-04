package risk

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/go-redis/redis/v8"
)

// Distillation watch (19.100): using a model's answers to train another
// model is against the providers' terms, and is done by sending very many
// requests that ask for the model's full reasoning or for training data,
// or the same templated single-turn request over and over. Two counters per
// account raise an alert (once in 6 hours each); nothing is stopped, the
// owner decides.

const (
	KindDistill  = "distill"  // requests that look like distillation (markers)
	KindTemplate = "template" // many single-turn requests with one system prompt
)

func init() {
	kindNames[KindDistill] = "疑似蒸馏 / 批量生成训练数据"
	kindNames[KindTemplate] = "疑似批量模板请求"
}

// TrackDistill counts a request with a distillation marker (24 hours). The
// alert names the marker only, never what the user wrote (19.104: API
// requests keep no content).
func TrackDistill(db *sql.DB, cache *redis.Client, userID int64, marker string) {
	if cache == nil || userID <= 0 {
		return
	}
	ctx := context.Background()
	counter := fmt.Sprintf("nio:distill:%d:%s", userID, time.Now().Format("20060102"))
	count, err := cache.Incr(ctx, counter).Result()
	if err != nil {
		return
	}
	if count == 1 {
		cache.Expire(ctx, counter, 26*time.Hour)
	}
	limit := int64(Current().DistillAlert)
	if count != limit {
		return
	}
	if ok, _ := cache.SetNX(ctx, fmt.Sprintf("nio:distill-alerted:%d", userID), 1, 6*time.Hour).Result(); !ok {
		return
	}
	Alert(db, KindDistill, userID, fmt.Sprintf("今天已有 %d 次 API 请求带有蒸馏 / 批量生成训练数据的特征（最近一次命中“%s”）。只提醒，没有限制；可在“用户管理 → 用量”里查看", count, marker))
}

// TrackTemplate counts a single-turn request by its system prompt (1 hour):
// thousands of one-message requests with the same system prompt look like a
// data-generation script, not a person. Only a hash of the prompt is kept,
// never its text (19.104).
func TrackTemplate(db *sql.DB, cache *redis.Client, userID int64, systemHash string) {
	if cache == nil || userID <= 0 || systemHash == "" {
		return
	}
	ctx := context.Background()
	counter := fmt.Sprintf("nio:template:%d:%s:%s", userID, systemHash, time.Now().Format("2006010215"))
	count, err := cache.Incr(ctx, counter).Result()
	if err != nil {
		return
	}
	if count == 1 {
		cache.Expire(ctx, counter, 2*time.Hour)
	}
	limit := int64(Current().TemplateAlert)
	if count != limit {
		return
	}
	if ok, _ := cache.SetNX(ctx, fmt.Sprintf("nio:template-alerted:%d", userID), 1, 6*time.Hour).Result(); !ok {
		return
	}
	Alert(db, KindTemplate, userID, fmt.Sprintf("1 小时内 %d 次只有一条消息的 API 请求用了同一个系统提示（提示编号 %s），像是脚本在批量生成数据（可能拿去训练别的模型）。只提醒，没有限制", count, systemHash))
}
