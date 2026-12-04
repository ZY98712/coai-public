package analysis

import (
	"chat/channel"
	"chat/globals"
	"chat/utils"
	"database/sql"
	"time"

	"github.com/go-redis/redis/v8"
)

type UserTypeForm struct {
	Normal       int64 `json:"normal"`
	ApiPaid      int64 `json:"api_paid"`
	BasicPlan    int64 `json:"basic_plan"`
	StandardPlan int64 `json:"standard_plan"`
	ProPlan      int64 `json:"pro_plan"`
	Total        int64 `json:"total"`
}

func getDates(t []time.Time) []string {
	return utils.Each[time.Time, string](t, func(date time.Time) string {
		return date.Format("1/2")
	})
}

func getFormat(t time.Time) string {
	return t.Format("2006-01-02")
}

func nowText() string { return time.Now().Format("2006-01-02 15:04:05") }

func getMinuteFormat(t time.Time) string {
	return t.Format("2006-01-02 15:04")
}

func GetSubscriptionUsers(db *sql.DB) int64 {
	var count int64
	// the time is the app's (Beijing time, as the rows are written) and
	// works on SQLite too (19.71: NOW() is the database's UTC clock, and
	// SQLite has no NOW())
	err := globals.QueryRowDb(db, `
   		SELECT COUNT(*) FROM subscription WHERE expired_at > ?
   	`, nowText()).Scan(&count)
	if err != nil {
		return 0
	}

	return count
}

func GetUserCount(db *sql.DB) int64 {
	var count int64
	if err := globals.QueryRowDb(db, `SELECT COUNT(*) FROM auth`).Scan(&count); err != nil {
		return 0
	}
	return count
}

func GetTpmToday(cache *redis.Client, user string) int64 {
	// this minute and last minute
	return utils.MustInt(cache, getTpmFormat(getMinuteFormat(time.Now()), user)) +
		utils.MustInt(cache, getTpmFormat(getMinuteFormat(time.Now().Add(-time.Minute)), user))
}

func GetRpmToday(cache *redis.Client, user string) int64 {
	// this minute and last minute
	return utils.MustInt(cache, getRpmFormat(getMinuteFormat(time.Now()), user)) +
		utils.MustInt(cache, getRpmFormat(getMinuteFormat(time.Now().Add(-time.Minute)), user))
}

// GetModelData: tokens per model for the last 7 days of the viewer's zone
// (19.90; the server's zone when loc is time.Local).
func GetModelData(cache *redis.Client, loc *time.Location) ModelChartForm {
	days := viewDays(loc, 7, time.Now())
	hours := newHourlyReader(cache, days)
	models := map[string]bool{}
	for _, model := range globals.SupportModels {
		models[model] = true
	}
	for model := range hours.fields(fieldModel) {
		models[model] = true
	}
	var value []ModelData
	for model := range models {
		data := ModelData{Model: model, Data: make([]int64, len(days))}
		for i, d := range days {
			data.Data[i] = hours.dayValue(d, ModelField(model), func(date string) int64 {
				return utils.MustInt(cache, getModelFormat(date, model))
			})
		}
		if utils.Sum(data.Data) != 0 {
			value = append(value, data)
		}
	}
	return ModelChartForm{Date: dayLabels(days), Value: value}
}

func GetSortedModelData(cache *redis.Client, loc *time.Location) ModelChartForm {
	form := GetModelData(cache, loc)
	form.Value = utils.Sort(form.Value, func(a ModelData, b ModelData) bool {
		if utils.Sum(a.Data) != utils.Sum(b.Data) {
			return utils.Sum(a.Data) > utils.Sum(b.Data)
		}
		return a.Model < b.Model
	})
	return form
}

func GetRequestData(cache *redis.Client, loc *time.Location) RequestChartForm {
	days := viewDays(loc, 7, time.Now())
	hours := newHourlyReader(cache, days)
	value := make([]int64, len(days))
	for i, d := range days {
		value[i] = hours.dayValue(d, FieldRequest, func(date string) int64 {
			return utils.MustInt(cache, getRequestFormat(date))
		})
	}
	return RequestChartForm{Date: dayLabels(days), Value: value}
}

func GetErrorData(cache *redis.Client, loc *time.Location) ErrorChartForm {
	days := viewDays(loc, 7, time.Now())
	hours := newHourlyReader(cache, days)
	value := make([]int64, len(days))
	for i, d := range days {
		value[i] = hours.dayValue(d, FieldError, func(date string) int64 {
			return utils.MustInt(cache, getErrorFormat(date))
		})
	}
	return ErrorChartForm{Date: dayLabels(days), Value: value}
}

func GetUserTypeData(db *sql.DB) (UserTypeForm, error) {
	var form UserTypeForm

	// get total users
	if err := globals.QueryRowDb(db, `
		SELECT COUNT(*) FROM auth
	`).Scan(&form.Total); err != nil {
		return form, err
	}

	// get subscription users count (current subscription)
	// level 1: basic plan, level 2: standard plan, level 3: pro plan
	if err := globals.QueryRowDb(db, `
		SELECT
			(SELECT COUNT(*) FROM subscription WHERE level = 1 AND expired_at > ?),
			(SELECT COUNT(*) FROM subscription WHERE level = 2 AND expired_at > ?),
			(SELECT COUNT(*) FROM subscription WHERE level = 3 AND expired_at > ?)
	`, nowText(), nowText(), nowText()).Scan(&form.BasicPlan, &form.StandardPlan, &form.ProPlan); err != nil {
		return form, err
	}

	// get normal users count (no subscription in `subscription` table and `quota` + `used` < initial quota in `quota` table)
	initialQuota := channel.SystemInstance.GetInitialQuota()
	if err := globals.QueryRowDb(db, `
		SELECT COUNT(*) FROM auth 
		WHERE id NOT IN (SELECT user_id FROM subscription WHERE total_month > 0)
		AND id IN (SELECT user_id FROM quota WHERE quota + used <= ?)
	`, initialQuota).Scan(&form.Normal); err != nil {
		return form, err
	}

	form.ApiPaid = form.Total - form.Normal - form.BasicPlan - form.StandardPlan - form.ProPlan

	return form, nil
}
