package admin

import (
	"chat/channel"
	"chat/gift"
	"chat/globals"
	"chat/utils"
	"database/sql"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// Margin report (19.61): for each model and day, what users were charged,
// what it cost upstream and what is left. Every price on the site is the
// official US dollar price times one factor, so:
//
//	revenue  = points charged × yuan per point (0.1 for top-ups; monthly
//	           cards give 12 points per yuan, about 0.083)
//	cost     = points ÷ points per official dollar (127.2) × what one
//	           official dollar costs the site (about 7 yuan)
//	fee      = revenue × payment fee (2.6%)
//	loss     = upstream cost nobody was charged for (19.63): requests charged
//	           0 points, memory helper calls, answers with no text, answers
//	           that broke off unbilled, pictures and videos not delivered
//	gift     = points given away (invitation codes…) and the extra points of
//	           monthly cards (19.71), minus card points taken back unused,
//	           × yuan per point (19.68)
//	margin   = revenue − gift − fee − cost − loss (the fee not on gifts)
//
// The sign-up gift is not revenue at all (19.81, owner's choice): the part
// of each request paid with it is left out of the model's revenue and its
// upstream cost is a loss ("signup"), so the model rows no longer look
// better than they are.
//
// Requests charged nothing (free models, included in a subscription) still
// cost their tokens: their cost is estimated from the tokens and the
// model's price rule. Requests that failed without an answer are not in the
// usage log. Admin accounts (root) give themselves points: by default their
// usage counts as test cost only (no revenue) and their orders are not
// counted as money received; the page can also leave them out or count them
// like users (19.62). The page also shows the money actually received (paid orders
// and refunds) in the period, since gift points bring no money.

// How the usage of admin accounts (root and other admins: points they gave
// themselves, so no money) is counted (19.62, chosen by the site owner):
const (
	AdminAsCost     = "cost"    // its upstream cost counts, no revenue (default)
	AdminExcluded   = "exclude" // left out entirely
	AdminAsCustomer = "include" // counted like any user (the 19.61 report)
)

type marginParams struct {
	Days int `json:"days"`
	// Month: a calendar month ("2026-11") instead of the last Days days
	// (19.95); Days is then the days of it counted (up to today)
	Month        string  `json:"month"`
	YuanPerPoint float64 `json:"yuan_per_point"`
	PointsPerUSD float64 `json:"points_per_usd"`
	CostPerUSD   float64 `json:"cost_per_usd"`
	FeePercent   float64 `json:"fee_percent"`
	Admin        string  `json:"admin"`
}

type MarginRow struct {
	Day          string  `json:"day"`
	Model        string  `json:"model"`
	Requests     int     `json:"requests"`
	FreeRequests int     `json:"free_requests"`
	InputTokens  int64   `json:"input_tokens"`
	OutputTokens int64   `json:"output_tokens"`
	Points       float64 `json:"points"`
	Revenue      float64 `json:"revenue"`
	Cost         float64 `json:"cost"`
	Fee          float64 `json:"fee"`
	Margin       float64 `json:"margin"`
	TestRequests int     `json:"test_requests"`         // requests of admin accounts counted as cost only
	TestCost     float64 `json:"test_cost"`             // their upstream cost (already in Cost)
	LossRequests int     `json:"loss_requests"`         // calls the site paid for alone (19.63)
	Loss         float64 `json:"loss"`                  // their upstream cost (not in Cost)
	Gift         float64 `json:"gift,omitempty"`        // face value of points given away (total only, 19.68)
	GiftPoints   float64 `json:"gift_points,omitempty"` // points paid with the sign-up gift (in Points, not in Revenue, 19.81)
}

// GiftRow is one kind of points given away in the period (19.68).
type GiftRow struct {
	Kind   string  `json:"kind"`
	Count  int     `json:"count"`
	Points float64 `json:"points"`
	Value  float64 `json:"value"` // yuan: points x yuan per point
}

// signupGiftDays: sign-up gifts are followed for this many days after they
// are given (the usage log keeps 90 days; past that, the earlier use can no
// longer be read).
const signupGiftDays = 89

// lossSignup: requests paid with the sign-up gift (19.81).
const lossSignup = gift.Signup

// lossGift: requests paid with other points given away for free (19.91):
// points the owner gave by hand, invitation codes, the built-in packages
// and referral commission turned into points. Like the sign-up gift they
// only cost what the upstream charged for them when they are used; points
// never used cost nothing (until 19.90 their face value came off the
// revenue when they were given).
const lossGift = "gift"

// freeGiftKinds are the gifts handled request by request.
var freeGiftKinds = []string{gift.Signup, gift.Manual, gift.Invitation, gift.Package, gift.Commission}

// freeLossKind is the loss row a free gift's use goes to.
func freeLossKind(kind string) string {
	if kind == gift.Signup {
		return lossSignup
	}
	return lossGift
}

// LossRow is one kind of upstream cost nobody was charged for.
type LossRow struct {
	Kind     string      `json:"kind"`
	Requests int         `json:"requests"`
	Cost     float64     `json:"cost"`
	Models   []LossModel `json:"models"` // which models, costliest first (19.72)
	// free gifts only (sign-up 19.81, the others 19.91): gifts given in the
	// period and their points, accounts that used some in the period and
	// the points they used
	Given       int     `json:"given,omitempty"`
	GivenPoints float64 `json:"given_points,omitempty"`
	Accounts    int     `json:"accounts,omitempty"`
	Points      float64 `json:"points,omitempty"`
}

// LossModel is the part of a loss kind that came from one model (and,
// when recorded, one reason the model stopped).
type LossModel struct {
	Model    string  `json:"model"`
	Reason   string  `json:"reason,omitempty"`
	Requests int     `json:"requests"`
	Cost     float64 `json:"cost"`
}

// lossUncharged: requests in the usage log charged 0 points (free models,
// included in a subscription, the charge failed).
const lossUncharged = "uncharged"

// ModelRate is a model the site charges a different number of points per
// official dollar than usual (its price was set by hand); its points are
// costed at its own rate (19.90).
type ModelRate struct {
	Model        string  `json:"model"`
	PointsPerUSD float64 `json:"points_per_usd"`
}

type MarginReport struct {
	Params marginParams `json:"params"`
	Rates  []ModelRate  `json:"rates"`  // models costed at their own rate
	Rows   []MarginRow  `json:"rows"`   // per day and model, newest first
	Models []MarginRow  `json:"models"` // per model over the period, largest revenue first
	Total  MarginRow    `json:"total"`  // the whole period
	Losses []LossRow    `json:"losses"` // abnormal cost by kind, largest first
	Gifts  []GiftRow    `json:"gifts"`  // points given away by kind (19.68)
	Paid   float64      `json:"paid"`   // yuan received from paid orders in the period
	// fixed costs spread over the period (domain, server...) and the margin
	// less them (19.92)
	Fixed        []FixedCostRow `json:"fixed"`
	FixedCost    float64        `json:"fixed_cost"`
	FixedMonthly float64        `json:"fixed_monthly"` // a month of them (19.93)
	Net          float64        `json:"net"`
	Refunded     float64        `json:"refunded"` // yuan refunded in the period
	// the period (19.95): first and last day, the months of fixed costs it
	// takes, and whether part of it is older than the usage log keeps
	From       string  `json:"from"`
	To         string  `json:"to"`
	Months     float64 `json:"months"`
	MonthDays  int     `json:"month_days,omitempty"` // days of the calendar month
	Incomplete bool    `json:"incomplete,omitempty"`
	// the calendar months that can be shown, this one first (server time)
	Available []string `json:"available_months"`
	// what the test accounts used (19.107): left out of every figure above
	Excluded TestExcluded `json:"excluded"`
}

// TestExcluded: the requests of the accounts marked as tests in the period
// and their upstream cost (19.107), shown apart, in no total.
type TestExcluded struct {
	Accounts int     `json:"accounts"`
	Requests int     `json:"requests"`
	Cost     float64 `json:"cost"`
}

// recentMonths: this month and the two before it ("2026-11", "2026-10"...).
func recentMonths(now time.Time) []string {
	this := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	return []string{this.Format("2006-01"), this.AddDate(0, -1, 0).Format("2006-01"), this.AddDate(0, -2, 0).Format("2006-01")}
}

// usageKeptDays: the usage log keeps 90 days (connection/database.go).
const usageKeptDays = 90

// openEnd: no end to the period (the last N days run to now).
const openEnd = "9999-12-31 23:59:59"

// marginPeriod is the period of a report: [from, to) in server time, the
// days counted and the months of fixed costs (19.95). The last N days
// count N/30 months (19.93); a past calendar month counts 1, the current
// one the share of it gone by (25 of 30 days: 25/30).
type marginPeriod struct {
	from, to          string
	firstDay, lastDay string
	days, monthDays   int
	months            float64
	incomplete        bool
}

func periodOf(p marginParams, now time.Time) marginPeriod {
	const layout = "2006-01-02 15:04:05"
	y, m, d := now.Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	if p.Month != "" {
		if start, err := time.ParseInLocation("2006-01", p.Month, now.Location()); err == nil {
			end := start.AddDate(0, 1, 0)
			monthDays := int(end.Sub(start).Hours()/24 + 0.5)
			last := end.AddDate(0, 0, -1)
			days := monthDays
			months := 1.0
			if !today.Before(start) && today.Before(end) {
				days = d
				last = today
				months = float64(d) / float64(monthDays)
			}
			return marginPeriod{
				from: start.Format(layout), to: end.Format(layout),
				firstDay: start.Format("2006-01-02"), lastDay: last.Format("2006-01-02"),
				days: days, monthDays: monthDays, months: months,
				incomplete: start.Before(today.AddDate(0, 0, -(usageKeptDays - 1))),
			}
		}
	}
	start := today.AddDate(0, 0, -(p.Days - 1))
	return marginPeriod{
		from: start.Format(layout), to: openEnd,
		firstDay: start.Format("2006-01-02"), lastDay: today.Format("2006-01-02"),
		days: p.Days, months: float64(p.Days) / 30,
	}
}

// validMonth: a calendar month the report can show, this month and the
// two before it (the usage log keeps 90 days).
func validMonth(month string, now time.Time) bool {
	start, err := time.ParseInLocation("2006-01", month, now.Location())
	if err != nil {
		return false
	}
	this := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	return !start.After(this) && !start.Before(this.AddDate(0, -2, 0))
}

func floatQuery(c *gin.Context, key string, def, min, max float64) float64 {
	v, err := strconv.ParseFloat(c.Query(key), 64)
	if err != nil || v < min || v > max {
		return def
	}
	return v
}

func round2(v float64) float64 { return float64(int64(v*100+0.5*sign(v))) / 100 }

func sign(v float64) float64 {
	if v < 0 {
		return -1
	}
	return 1
}

// freePoints: points the tokens of uncharged requests would have cost at
// the model's price rule.
func freePoints(model string, requests int, input, output int64) float64 {
	if channel.ChargeInstance == nil {
		return 0
	}
	charge := channel.ChargeInstance.GetCharge(model)
	if charge == nil {
		return 0
	}
	switch charge.GetType() {
	case globals.TokenBilling:
		return (float64(input)*float64(charge.GetInput()) + float64(output)*float64(charge.GetOutput())) / 1000
	case globals.TimesBilling:
		return float64(requests) * float64(charge.GetOutput())
	}
	return 0
}

func buildMarginReport(db *sql.DB, p marginParams, now time.Time) (*MarginReport, error) {
	period := periodOf(p, now)
	p.Days = period.days
	from, to := period.from, period.to
	rows, err := globals.QueryDb(db, `
		SELECT SUBSTR(l.created_at, 1, 10), l.model, COALESCE(a.is_admin, FALSE), (ta.user_id IS NOT NULL), COUNT(*),
			COALESCE(SUM(CASE WHEN l.quota <= 0 THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(l.input_tokens), 0), COALESCE(SUM(l.output_tokens), 0),
			COALESCE(SUM(CASE WHEN l.quota <= 0 THEN l.input_tokens ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN l.quota <= 0 THEN l.output_tokens ELSE 0 END), 0),
			COALESCE(SUM(l.quota), 0)
		FROM usage_log l LEFT JOIN auth a ON a.id = l.user_id LEFT JOIN test_account ta ON ta.user_id = l.user_id
		WHERE l.created_at >= ? AND l.created_at < ?
		GROUP BY SUBSTR(l.created_at, 1, 10), l.model, COALESCE(a.is_admin, FALSE), (ta.user_id IS NOT NULL)`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	// money received; orders of admin accounts are the owner's own tests.
	// Test accounts are always left out (19.107).
	notAdmin := notTestAccount
	if p.Admin != AdminAsCustomer {
		notAdmin += " AND COALESCE(a.is_admin, FALSE) = FALSE"
	}
	excluded := TestExcluded{}
	given := freeGiftUse(db, from, to, now, notAdmin)

	costPerPoint := p.CostPerUSD / p.PointsPerUSD
	report := &MarginReport{Params: p, Rates: []ModelRate{}, Rows: []MarginRow{}, Models: []MarginRow{}, Losses: []LossRow{},
		From: period.firstDay, To: period.lastDay, Months: math.Round(period.months*10000) / 10000,
		MonthDays: period.monthDays, Incomplete: period.incomplete, Available: recentMonths(now)}
	rates := newModelRates(p, costPerPoint)
	byDay := map[string]*MarginRow{}
	losses := map[string]*LossRow{}
	lossModels := map[string]map[string]*LossModel{}
	addLoss := func(kind, model, reason string, requests int, cost float64) {
		l := losses[kind]
		if l == nil {
			l = &LossRow{Kind: kind}
			losses[kind] = l
			lossModels[kind] = map[string]*LossModel{}
		}
		l.Requests += requests
		l.Cost += cost
		m := lossModels[kind][model+"\x00"+reason]
		if m == nil {
			m = &LossModel{Model: model, Reason: reason}
			lossModels[kind][model+"\x00"+reason] = m
		}
		m.Requests += requests
		m.Cost += cost
	}
	rowOf := func(day, model string) *MarginRow {
		r := byDay[day+"\x00"+model]
		if r == nil {
			r = &MarginRow{Day: day, Model: model}
			byDay[day+"\x00"+model] = r
		}
		return r
	}
	for rows.Next() {
		var day, model string
		var admin, test bool
		var requests, free int
		var input, output, freeIn, freeOut int64
		var points float64
		if err := rows.Scan(&day, &model, &admin, &test, &requests, &free, &input, &output, &freeIn, &freeOut, &points); err != nil {
			return nil, err
		}
		if test {
			// a test account: shown apart, in no figure (19.107)
			excluded.Requests += requests
			excluded.Cost += (points + freePoints(model, free, freeIn, freeOut)) * rates.cost(model)
			continue
		}
		if admin && p.Admin == AdminExcluded {
			continue
		}
		r := rowOf(day, model)
		chargedCost := points * rates.cost(model)
		freeCost := freePoints(model, free, freeIn, freeOut) * rates.cost(model)
		r.Requests += requests
		r.InputTokens += input
		r.OutputTokens += output
		if admin && p.Admin != AdminAsCustomer {
			// points an admin gave itself: no money, only the cost
			r.Cost += chargedCost + freeCost
			r.TestRequests += requests
			r.TestCost += chargedCost + freeCost
		} else {
			// the part paid with points given away (sign-up gift, gifts by
			// hand, invitation codes...): no money came in, its upstream
			// cost is a loss
			uses := given.byRow[giftKey(day, model, admin)]
			usedPoints := 0.0
			for _, u := range uses {
				usedPoints += u.points
			}
			scale := 1.0
			if usedPoints > points && usedPoints > 0 {
				scale = points / usedPoints
			}
			usedPoints *= scale
			giftCost := usedPoints * rates.cost(model)
			revenue := (points - usedPoints) * p.YuanPerPoint
			r.Cost += chargedCost - giftCost
			r.FreeRequests += free
			r.Points += points
			r.GiftPoints += usedPoints
			r.Revenue += revenue
			r.Fee += revenue * p.FeePercent / 100
			for _, kind := range []string{lossSignup, lossGift} {
				u, ok := uses[kind]
				if !ok || u.requests == 0 {
					continue
				}
				cost := u.points * scale * rates.cost(model)
				r.Loss += cost
				r.LossRequests += u.requests
				addLoss(kind, model, "", u.requests, cost)
			}
			if free > 0 {
				r.Loss += freeCost
				r.LossRequests += free
				addLoss(lossUncharged, model, "", free, freeCost)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// calls the site paid for alone (19.63)
	lossRows, err := globals.QueryDb(db, `
		SELECT SUBSTR(x.created_at, 1, 10), x.model, x.kind, COALESCE(x.reason, ''), COALESCE(a.is_admin, FALSE), (ta.user_id IS NOT NULL), COUNT(*), COALESCE(SUM(x.points), 0)
		FROM usage_loss x LEFT JOIN auth a ON a.id = x.user_id LEFT JOIN test_account ta ON ta.user_id = x.user_id
		WHERE x.created_at >= ? AND x.created_at < ?
		GROUP BY SUBSTR(x.created_at, 1, 10), x.model, x.kind, COALESCE(x.reason, ''), COALESCE(a.is_admin, FALSE), (ta.user_id IS NOT NULL)`, from, to)
	if err != nil {
		globals.Warn("[margin] cannot read the losses: " + err.Error())
	} else {
		defer lossRows.Close()
		for lossRows.Next() {
			var day, model, kind, reason string
			var admin, test bool
			var count int
			var points float64
			if err := lossRows.Scan(&day, &model, &kind, &reason, &admin, &test, &count, &points); err != nil {
				return nil, err
			}
			if test {
				excluded.Requests += count
				excluded.Cost += points * rates.cost(model)
				continue
			}
			if admin && p.Admin == AdminExcluded {
				continue
			}
			r := rowOf(day, model)
			cost := points * rates.cost(model)
			if admin && p.Admin == AdminAsCost {
				r.Cost += cost
				r.TestRequests += count
				r.TestCost += cost
				continue
			}
			r.Loss += cost
			r.LossRequests += count
			addLoss(kind, model, reason, count, cost)
		}
	}
	for _, r := range byDay {
		r.Margin = r.Revenue - r.Fee - r.Cost - r.Loss
	}
	report.Rates = rates.list()
	for kind, st := range given.stats {
		if st.given > 0 && losses[kind] == nil {
			losses[kind] = &LossRow{Kind: kind}
			lossModels[kind] = map[string]*LossModel{}
		}
		if l := losses[kind]; l != nil {
			l.Given, l.GivenPoints, l.Accounts, l.Points = st.given, round2(st.givenPoints), st.accounts, round2(st.points)
		}
	}
	for kind, l := range losses {
		l.Cost = round2(l.Cost)
		l.Models = []LossModel{}
		for _, m := range lossModels[kind] {
			m.Cost = round2(m.Cost)
			l.Models = append(l.Models, *m)
		}
		sort.Slice(l.Models, func(i, j int) bool {
			if l.Models[i].Cost != l.Models[j].Cost {
				return l.Models[i].Cost > l.Models[j].Cost
			}
			return l.Models[i].Model < l.Models[j].Model
		})
		report.Losses = append(report.Losses, *l)
	}
	sort.Slice(report.Losses, func(i, j int) bool { return report.Losses[i].Cost > report.Losses[j].Cost })

	byModel := map[string]*MarginRow{}
	for _, r := range byDay {
		report.Rows = append(report.Rows, *r)
		agg := byModel[r.Model]
		if agg == nil {
			agg = &MarginRow{Model: r.Model}
			byModel[r.Model] = agg
		}
		for _, t := range []*MarginRow{agg, &report.Total} {
			t.Requests += r.Requests
			t.FreeRequests += r.FreeRequests
			t.TestRequests += r.TestRequests
			t.InputTokens += r.InputTokens
			t.OutputTokens += r.OutputTokens
			t.Points += r.Points
			t.Revenue += r.Revenue
			t.Cost += r.Cost
			t.TestCost += r.TestCost
			t.LossRequests += r.LossRequests
			t.Loss += r.Loss
			t.Fee += r.Fee
			t.Margin += r.Margin
			t.GiftPoints += r.GiftPoints
		}
	}
	for _, agg := range byModel {
		report.Models = append(report.Models, *agg)
	}
	larger := func(a, b MarginRow) bool {
		if a.Revenue != b.Revenue {
			return a.Revenue > b.Revenue
		}
		return a.Cost+a.Loss > b.Cost+b.Loss
	}
	sort.Slice(report.Rows, func(i, j int) bool {
		if report.Rows[i].Day != report.Rows[j].Day {
			return report.Rows[i].Day > report.Rows[j].Day
		}
		return larger(report.Rows[i], report.Rows[j])
	})
	sort.Slice(report.Models, func(i, j int) bool { return larger(report.Models[i], report.Models[j]) })
	for _, list := range [][]MarginRow{report.Rows, report.Models} {
		for i := range list {
			roundRow(&list[i])
		}
	}
	// discounts (19.68): agent codes worth more points than the agent paid,
	// and the card points taken back unused ("plan_return", negative). Spent
	// like bought points, the points were counted as revenue at the top-up
	// price, so the discount comes off when it is given (the payment fee is
	// not paid on it either). The points given away for free are handled
	// above, request by request (sign-up 19.81, the others 19.91).
	report.Gifts = []GiftRow{}
	if gifts, err := globals.QueryDb(db, `SELECT g.kind, COUNT(*), COALESCE(SUM(g.points), 0) FROM quota_gift g
		LEFT JOIN auth a ON a.id = g.user_id WHERE g.created_at >= ? AND g.created_at < ? AND g.kind NOT IN (?, ?, ?, ?, ?)`+notAdmin+` GROUP BY g.kind`,
		from, to, gift.Signup, gift.Manual, gift.Invitation, gift.Package, gift.Commission); err == nil {
		for gifts.Next() {
			var g GiftRow
			if gifts.Scan(&g.Kind, &g.Count, &g.Points) == nil {
				g.Value = round2(g.Points * p.YuanPerPoint)
				g.Points = round2(g.Points)
				report.Gifts = append(report.Gifts, g)
				report.Total.Gift += g.Value
			}
		}
		_ = gifts.Close()
	}
	// monthly cards give more points per yuan (19.71): spent, every point
	// counts as revenue at the top-up price, so the extra points of each
	// card bought in the period are a discount, taken off when it is bought
	// (worked out from the paid orders, so earlier cards count too). The
	// unused card points taken back at the end of a period come back as
	// "plan_return" (negative) above.
	var bonusOrders int
	var bonusPoints, bonusValue sql.NullFloat64
	if p.YuanPerPoint > 0 {
		_ = globals.QueryRowDb(db, `SELECT COUNT(*), SUM(o.quota - o.amount / 100.0 / ?), SUM(o.quota * ? - o.amount / 100.0)
			FROM payment_order o LEFT JOIN auth a ON a.id = o.user_id
			WHERE o.paid_at >= ? AND o.paid_at < ? AND o.state IN ('paid', 'refunded') AND o.plan_id <> '' AND o.quota * ? > o.amount / 100.0`+notAdmin,
			p.YuanPerPoint, p.YuanPerPoint, from, to, p.YuanPerPoint).Scan(&bonusOrders, &bonusPoints, &bonusValue)
	}
	if bonusOrders > 0 && bonusValue.Float64 > 0 {
		report.Gifts = append(report.Gifts, GiftRow{Kind: gift.PlanBonus, Count: bonusOrders,
			Points: round2(bonusPoints.Float64), Value: round2(bonusValue.Float64)})
		report.Total.Gift += round2(bonusValue.Float64)
	}

	sort.Slice(report.Gifts, func(i, j int) bool { return report.Gifts[i].Value > report.Gifts[j].Value })
	if report.Total.Gift != 0 {
		// no payment fee on the points given away; the points taken back
		// (negative) were paid for, so their fee counts again
		feeBack := report.Total.Gift * p.FeePercent / 100
		if feeBack > report.Total.Fee {
			feeBack = report.Total.Fee
		}
		report.Total.Fee -= feeBack
		report.Total.Margin += feeBack - report.Total.Gift
	}
	roundRow(&report.Total)

	// fixed costs (19.92), dollars at the cost of an official dollar
	report.Fixed = []FixedCostRow{}
	for _, fc := range loadFixedCosts() {
		cost := round2(fixedMonthly(fc, p.CostPerUSD) * period.months)
		monthly := round2(fixedMonthly(fc, p.CostPerUSD))
		report.Fixed = append(report.Fixed, FixedCostRow{FixedCost: fc, Monthly: monthly, Cost: cost})
		report.FixedCost += cost
		report.FixedMonthly += monthly
	}
	report.FixedCost = round2(report.FixedCost)
	report.FixedMonthly = round2(report.FixedMonthly)
	report.Net = round2(report.Total.Margin - report.FixedCost)

	var paid, refunded sql.NullInt64
	_ = globals.QueryRowDb(db, `SELECT SUM(o.amount) FROM payment_order o LEFT JOIN auth a ON a.id = o.user_id
		WHERE o.paid_at >= ? AND o.paid_at < ? AND o.state IN ('paid', 'refunded')`+notAdmin, from, to).Scan(&paid)
	_ = globals.QueryRowDb(db, `SELECT SUM(o.amount) FROM payment_order o LEFT JOIN auth a ON a.id = o.user_id
		WHERE o.refunded_at >= ? AND o.refunded_at < ? AND o.state = 'refunded'`+notAdmin, from, to).Scan(&refunded)
	report.Paid = float64(paid.Int64) / 100
	report.Refunded = float64(refunded.Int64) / 100
	excluded.Accounts = countTestAccounts(db)
	excluded.Cost = round2(excluded.Cost)
	report.Excluded = excluded
	return report, nil
}

func roundRow(r *MarginRow) {
	r.Points = round2(r.Points)
	r.Revenue = round2(r.Revenue)
	r.Cost = round2(r.Cost)
	r.Fee = round2(r.Fee)
	r.Margin = round2(r.Margin)
	r.TestCost = round2(r.TestCost)
	r.Loss = round2(r.Loss)
	r.Gift = round2(r.Gift)
	r.GiftPoints = round2(r.GiftPoints)
}

// modelRates gives each model's upstream cost per point (19.90). A model
// is normally charged UpstreamPointsPerUSD points per official dollar (the
// page's "points per dollar" field); a model whose current price means
// another rate (set by hand in the price settings) is costed at its own
// rate, worked out from its official price.
type modelRates struct {
	p       marginParams
	usual   float64 // cost per point at the page's rate
	byModel map[string]modelRate
}

type modelRate struct {
	perPoint float64 // cost per point; 0: the usual
}

func newModelRates(p marginParams, usual float64) *modelRates {
	return &modelRates{p: p, usual: usual, byModel: map[string]modelRate{}}
}

func (m *modelRates) of(model string) modelRate {
	if r, ok := m.byModel[model]; ok {
		return r
	}
	r := modelRate{}
	if channel.ChargeInstance != nil {
		if charge := channel.ChargeInstance.GetCharge(model); charge != nil && charge.GetType() == globals.TokenBilling {
			rate := utils.SitePointsPerUSD(model, charge.GetInput())
			if rate > 0 && math.Abs(rate-utils.UpstreamPointsPerUSD) > 0.5 {
				r.perPoint = m.p.CostPerUSD / rate
			}
		}
	}
	m.byModel[model] = r
	return r
}

// cost is the upstream cost of one point of model.
func (m *modelRates) cost(model string) float64 {
	if r := m.of(model); r.perPoint > 0 {
		return r.perPoint
	}
	return m.usual
}

func (m *modelRates) list() []ModelRate {
	result := []ModelRate{}
	for model, r := range m.byModel {
		if r.perPoint > 0 {
			result = append(result, ModelRate{Model: model, PointsPerUSD: math.Round(m.p.CostPerUSD/r.perPoint*100) / 100})
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Model < result[j].Model })
	return result
}

// MarginReportAPI: GET /admin/report/margin?days=&month=2026-11&yuan_per_point=&points_per_usd=&cost_per_usd=&fee_percent=&admin=cost|exclude|include
func MarginReportAPI(c *gin.Context) {
	p := marginParams{
		Days:         int(floatQuery(c, "days", 30, 1, 90)),
		YuanPerPoint: floatQuery(c, "yuan_per_point", 0.1, 0.001, 10),
		PointsPerUSD: floatQuery(c, "points_per_usd", utils.UpstreamPointsPerUSD, 1, 100000),
		CostPerUSD:   floatQuery(c, "cost_per_usd", 7, 0, 100),
		FeePercent:   floatQuery(c, "fee_percent", 2.6, 0, 50),
		Admin:        c.DefaultQuery("admin", AdminAsCost),
	}
	if month := c.Query("month"); validMonth(month, time.Now()) {
		p.Month = month
	}
	if p.Admin != AdminExcluded && p.Admin != AdminAsCustomer {
		p.Admin = AdminAsCost
	}
	report, err := buildMarginReport(utils.GetDBFromContext(c), p, time.Now())
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "data": report})
}

type giftUse struct {
	points   float64
	requests int
}

// freeGifts: the use of the points given away for free in the period.
type freeGifts struct {
	byRow map[string]map[string]giftUse // giftKey(day, model, admin) -> loss kind -> use
	stats map[string]*giftStats         // loss kind -> totals
}

type giftStats struct {
	given       int     // gifts given in the period
	givenPoints float64 // their points
	accounts    int     // accounts that used some in the period
	points      float64 // points used in the period
}

func giftKey(day, model string, admin bool) string {
	if admin {
		return day + "\x00" + model + "\x001"
	}
	return day + "\x00" + model + "\x000"
}

// clock18 reads a stored time as "2006-01-02 15:04:05" (a driver that
// parses times gives "2006-01-02T15:04:05Z"; the clock is the stored one).
func clock18(v string) string {
	v = strings.TrimSpace(v)
	if len(v) > 19 {
		v = v[:19]
	}
	return strings.Replace(v, "T", " ", 1)
}

// freeGiftUse works out which requests in the period were paid with points
// given away for free (sign-up gift 19.81; gifts by hand, invitation codes,
// packages and commission 19.91). Gifts are spent before bought points and
// in the order they were given: each account's requests are taken in order,
// using up the gifts it had received by then; a request that used the last
// of one is split. Points never used count nothing.
func freeGiftUse(db *sql.DB, from, to string, now time.Time, notAdmin string) freeGifts {
	use := freeGifts{byRow: map[string]map[string]giftUse{}, stats: map[string]*giftStats{}}
	statOf := func(kind string) *giftStats {
		st := use.stats[kind]
		if st == nil {
			st = &giftStats{}
			use.stats[kind] = st
		}
		return st
	}
	since := now.AddDate(0, 0, -signupGiftDays).Format("2006-01-02 15:04:05")
	type grant struct {
		lossKind string
		at       string
		left     float64
	}
	type account struct {
		admin  bool
		grants []*grant // in the order given
		next   int      // grants[:next] were given before the current request
		used   map[string]bool
	}
	accounts := map[int64]*account{}
	kinds := "?, ?, ?, ?, ?"
	kindArgs := []interface{}{freeGiftKinds[0], freeGiftKinds[1], freeGiftKinds[2], freeGiftKinds[3], freeGiftKinds[4]}

	args := append(append([]interface{}{}, kindArgs...), since)
	rows, err := globals.QueryDb(db, `
		SELECT g.user_id, g.kind, g.points, SUBSTR(g.created_at, 1, 19), COALESCE(a.is_admin, FALSE)
		FROM quota_gift g LEFT JOIN auth a ON a.id = g.user_id
		WHERE g.kind IN (`+kinds+`) AND g.created_at >= ?`+notAdmin+`
		ORDER BY g.user_id, g.created_at, g.id`, args...)
	if err != nil {
		globals.Warn("[margin] cannot read the gifts: " + err.Error())
		return use
	}
	for rows.Next() {
		var uid int64
		var kind, at string
		var points float64
		var admin bool
		if rows.Scan(&uid, &kind, &points, &at, &admin) != nil {
			continue
		}
		at = clock18(at)
		lossKind := freeLossKind(kind)
		if at >= from && at < to {
			st := statOf(lossKind)
			st.given++
			st.givenPoints += points
		}
		if points <= 0 {
			continue
		}
		acc := accounts[uid]
		if acc == nil {
			acc = &account{admin: admin, used: map[string]bool{}}
			accounts[uid] = acc
		}
		acc.grants = append(acc.grants, &grant{lossKind: lossKind, at: at, left: points})
	}
	_ = rows.Close()
	if len(accounts) == 0 {
		return use
	}

	args = append(append(append([]interface{}{}, kindArgs...), since), kindArgs...)
	args = append(args, since)
	usage, err := globals.QueryDb(db, `
		SELECT l.user_id, SUBSTR(l.created_at, 1, 19), l.model, l.quota
		FROM usage_log l
		WHERE l.quota > 0 AND l.user_id IN (
			SELECT g.user_id FROM quota_gift g LEFT JOIN auth a ON a.id = g.user_id
			WHERE g.kind IN (`+kinds+`) AND g.created_at >= ?`+notAdmin+`)
		  AND l.created_at >= (SELECT MIN(g2.created_at) FROM quota_gift g2
			WHERE g2.user_id = l.user_id AND g2.kind IN (`+kinds+`) AND g2.created_at >= ?)
		ORDER BY l.user_id, l.created_at, l.id`, args...)
	if err != nil {
		globals.Warn("[margin] cannot read the use of the gifts: " + err.Error())
		return use
	}
	defer usage.Close()
	for usage.Next() {
		var uid int64
		var at, model string
		var quota float64
		if usage.Scan(&uid, &at, &model, &quota) != nil {
			continue
		}
		acc := accounts[uid]
		if acc == nil {
			continue
		}
		at = clock18(at)
		for acc.next < len(acc.grants) && acc.grants[acc.next].at <= at {
			acc.next++
		}
		if at >= to {
			continue // after the period: it cannot change what was used in it
		}
		inPeriod := at >= from
		key := giftKey(at[:10], model, acc.admin)
		counted := map[string]bool{}
		for _, g := range acc.grants[:acc.next] {
			if quota <= 0 {
				break
			}
			if g.left <= 0 {
				continue
			}
			part := math.Min(quota, g.left)
			g.left -= part
			quota -= part
			if !inPeriod {
				continue
			}
			row := use.byRow[key]
			if row == nil {
				row = map[string]giftUse{}
				use.byRow[key] = row
			}
			u := row[g.lossKind]
			u.points += part
			if !counted[g.lossKind] {
				counted[g.lossKind] = true
				u.requests++
			}
			row[g.lossKind] = u
			st := statOf(g.lossKind)
			st.points += part
			if !acc.used[g.lossKind] {
				acc.used[g.lossKind] = true
				st.accounts++
			}
		}
	}
	return use
}
