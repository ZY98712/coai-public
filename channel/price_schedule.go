package channel

import (
	"chat/globals"
	"chat/utils"
	"fmt"
	"math"
	"time"
)

// Official price changes announced in advance. When the time comes, a model
// whose price on the site is still the old official price is moved to the
// new one (official dollars x the usual points per dollar), so nobody has to
// remember the date. A price an administrator set by hand to something else
// is left alone.
type PriceChange struct {
	Model string
	// At: when the new price starts. Google bills by Pacific time, so
	// midnight Pacific (08:00 UTC in winter).
	At time.Time
	// US dollars per 1M tokens, before and after.
	BeforeInput, BeforeOutput float64
	AfterInput, AfterOutput   float64
}

func pacificMidnight(date string) time.Time {
	t, err := time.Parse("2006-01-02 15:04", date+" 08:00")
	if err != nil {
		panic(err)
	}
	return t.UTC()
}

// PriceChanges: Gemini pricing page https://aistudio.google.com/docs/pricing
// (read 2026-11-20): Gemini 4 Carbon and Argon double on 2026-12-01, Gemini
// 3.8 Flash and 3.6 Flash double on 2027-01-01.
var PriceChanges = []PriceChange{
	{Model: "gemini-4-carbon", At: pacificMidnight("2026-12-01"), BeforeInput: 2, BeforeOutput: 10, AfterInput: 4, AfterOutput: 20},
	{Model: "gemini-4-argon", At: pacificMidnight("2026-12-01"), BeforeInput: 2, BeforeOutput: 10, AfterInput: 4, AfterOutput: 20},
	{Model: "gemini-3.8-flash", At: pacificMidnight("2027-01-01"), BeforeInput: 0.75, BeforeOutput: 3.75, AfterInput: 1.5, AfterOutput: 7.5},
	{Model: "gemini-3.6-flash", At: pacificMidnight("2027-01-01"), BeforeInput: 0.75, BeforeOutput: 3.75, AfterInput: 1.5, AfterOutput: 7.5},
}

// pointsPer1K converts dollars per 1M tokens into the site's points per 1K
// tokens.
func pointsPer1K(usdPerMillion float64) float32 {
	return float32(math.Round(usdPerMillion*utils.UpstreamPointsPerUSD/1000*1e6) / 1e6)
}

func samePrice(a, b float32) bool {
	return math.Abs(float64(a-b)) < 1e-4
}

// dueChanges lists the changes that apply now: the time has come and the
// model is still charged the old official price.
func dueChanges(seq ChargeSequence, changes []PriceChange, now time.Time) []PriceChange {
	var due []PriceChange
	for _, c := range changes {
		if now.Before(c.At) {
			continue
		}
		for _, rule := range seq {
			if rule.Type != globals.TokenBilling || !utils.Contains(c.Model, rule.Models) {
				continue
			}
			if samePrice(rule.Input, pointsPer1K(c.BeforeInput)) && samePrice(rule.Output, pointsPer1K(c.BeforeOutput)) {
				due = append(due, c)
			}
			break
		}
	}
	return due
}

// applyChanges moves each model to its new price; a model that shares a rule
// with other models gets a rule of its own.
func applyChanges(seq *ChargeSequence, due []PriceChange) {
	for _, c := range due {
		for i, rule := range *seq {
			if !utils.Contains(c.Model, rule.Models) {
				continue
			}
			if len(rule.Models) == 1 {
				(*seq)[i].Input = pointsPer1K(c.AfterInput)
				(*seq)[i].Output = pointsPer1K(c.AfterOutput)
				break
			}
			rest := make([]string, 0, len(rule.Models)-1)
			for _, m := range rule.Models {
				if m != c.Model {
					rest = append(rest, m)
				}
			}
			(*seq)[i].Models = rest
			own := rule.clone()
			own.Models = []string{c.Model}
			own.Input = pointsPer1K(c.AfterInput)
			own.Output = pointsPer1K(c.AfterOutput)
			addRule(seq, own)
			break
		}
	}
}

// ApplyPriceChanges moves the models whose new official price has started.
func (m *ChargeManager) ApplyPriceChanges(now time.Time) ([]string, error) {
	due := dueChanges(m.current().sequence, PriceChanges, now)
	if len(due) == 0 {
		return nil, nil
	}
	err := m.mutate(func(seq *ChargeSequence) error {
		applyChanges(seq, dueChanges(*seq, PriceChanges, now))
		return nil
	})
	if err != nil {
		return nil, err
	}
	var models []string
	for _, c := range due {
		models = append(models, c.Model)
		globals.Info(fmt.Sprintf("[charge] %s moved to the new official price $%g / $%g per 1M tokens (%g / %g points per 1K)",
			c.Model, c.AfterInput, c.AfterOutput, pointsPer1K(c.AfterInput), pointsPer1K(c.AfterOutput)))
	}
	return models, nil
}

// WatchPriceChanges checks now, then at the next scheduled change or in an
// hour, whichever comes first (19.71: changes were applied up to 59 minutes
// late, billed at the old price while the provider already charged more).
func (m *ChargeManager) WatchPriceChanges() {
	for {
		now := time.Now()
		if _, err := m.ApplyPriceChanges(now); err != nil {
			globals.Warn(fmt.Sprintf("[charge] scheduled price change failed: %s", err.Error()))
		}
		time.Sleep(nextPriceCheck(PriceChanges, time.Now()))
	}
}

// nextPriceCheck is how long to wait: until the next change that is still
// to come (plus a second), at most an hour.
func nextPriceCheck(changes []PriceChange, now time.Time) time.Duration {
	wait := time.Hour
	for _, c := range changes {
		if d := c.At.Sub(now) + time.Second; d > 0 && d < wait {
			wait = d
		}
	}
	return wait
}
