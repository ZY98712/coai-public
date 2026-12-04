package admin

import (
	"chat/adapter"
	"chat/admin/analysis"
	"chat/connection"
	"chat/utils"
	"time"

	"github.com/go-redis/redis/v8"
)

func IncrErrorRequest(cache *redis.Client) {
	utils.IncrOnce(cache, getErrorFormat(getDay()), time.Hour*24*7*2)
	analysis.RecordHourly(cache, analysis.FieldError, 1, time.Now())
}

func IncrBillingRequest(cache *redis.Client, amount int64) {
	utils.IncrWithExpire(cache, getBillingFormat(getDay()), amount, time.Hour*24*30*2)
	utils.IncrWithExpire(cache, getMonthBillingFormat(getMonth()), amount, time.Hour*24*30*2)
}

func IncrRequest(cache *redis.Client) {
	utils.IncrOnce(cache, getRequestFormat(getDay()), time.Hour*24*7*2)
	analysis.RecordHourly(cache, analysis.FieldRequest, 1, time.Now())
}

func IncrModelRequest(cache *redis.Client, model string, tokens int64) {
	utils.IncrWithExpire(cache, getModelFormat(getDay(), model), tokens, time.Hour*24*7*2)
	analysis.RecordHourly(cache, analysis.ModelField(model), tokens, time.Now())
}

func AnalyseRequest(model string, buffer *utils.Buffer, err error) {
	instance := connection.Cache
	if instance == nil {
		return // no cache yet (tests, early start-up)
	}

	if adapter.IsAvailableError(err) {
		IncrErrorRequest(instance)
		return
	}

	IncrRequest(instance)
	IncrModelRequest(instance, model, int64(buffer.CountToken()))
}
