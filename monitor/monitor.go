// Package monitor keeps the recent outcome of upstream requests (19.61):
// per channel, for the owner's alerts (a provider keeps failing, its
// account ran out of balance or quota), and per model, for the "故障中"
// mark in the model list. Only failures on the provider's side count;
// mistakes in the request (too long, refused content, cancelled by the
// user) do not.
package monitor

import (
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Window is how far back the outcomes are looked at.
const Window = 10 * time.Minute

type outcome struct {
	at  time.Time
	ok  bool
	msg string
}

var (
	mu        sync.Mutex
	byChannel = map[string][]outcome{}
	byModel   = map[string][]outcome{}
	quota     = map[string]string{} // channel -> latest balance/quota error, until read
	now       = time.Now            // replaced in tests
)

const keep = 200 // outcomes kept per channel or model

func push(m map[string][]outcome, key string, o outcome) {
	list := append(m[key], o)
	cut := 0
	limit := o.at.Add(-15 * time.Minute)
	for cut < len(list) && (list[cut].at.Before(limit) || len(list)-cut > keep) {
		cut++
	}
	m[key] = list[cut:]
}

// clientError: errors caused by the request itself, not the provider.
var clientError = regexp.MustCompile(`(?i)\b400\b|invalid_request|invalid request|context.?length|too long|maximum context|content.?policy|content_filter|safety|moderation|已被拦截|余额不足：本次请求|prompt is too long|unsupported|not supported|cancell?ed\b|interrupted`)

// providerFault: matches clientError's words but is the provider's or the
// channel's problem — the server's region blocked ("country, region, or
// territory not supported"). An upstream stalling ("context cancellation
// while reading body") no longer matches "cancel" either (19.67).
var providerFault = regexp.MustCompile(`(?i)(country|region|territor).{0,40}not supported|unsupported_country|unsupported country|unsupported region|Client\.Timeout|while reading body`)

// quotaError: the provider account is out of money or quota.
var quotaError = regexp.MustCompile(`(?i)insufficient_quota|exceeded your current quota|credit balance is too low|billing|payment required|\b402\b|insufficient balance|out of credits|spending limit|quota exceeded|账户余额不足|欠费`)

// CountsAsFailure tells whether an error is the provider's fault.
func CountsAsFailure(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	if quotaError.MatchString(msg) || providerFault.MatchString(msg) {
		return true
	}
	return !clientError.MatchString(msg)
}

func short(msg string) string {
	msg = strings.Join(strings.Fields(msg), " ")
	if r := []rune(msg); len(r) > 160 {
		msg = string(r[:160]) + "..."
	}
	return msg
}

// RecordChannel records one attempt at a channel.
func RecordChannel(channel string, err error) {
	if err != nil && !CountsAsFailure(err) {
		return
	}
	countHour(KindChannel, channel, err) // the hourly counts (19.80)
	mu.Lock()
	defer mu.Unlock()
	o := outcome{at: now(), ok: err == nil}
	if err != nil {
		o.msg = short(err.Error())
		if quotaError.MatchString(err.Error()) {
			quota[channel] = o.msg
		}
	}
	push(byChannel, channel, o)
}

// RecordModel records the final outcome of a request for a model (after
// every channel was tried).
func RecordModel(model string, err error) {
	if model == "" || (err != nil && !CountsAsFailure(err)) {
		return
	}
	countHour(KindModel, model, err) // the hourly counts (19.80)
	mu.Lock()
	defer mu.Unlock()
	o := outcome{at: now(), ok: err == nil}
	if err != nil {
		o.msg = short(err.Error())
	}
	push(byModel, model, o)
}

type stats struct {
	total, failed int
	last          string
}

func recent(list []outcome) stats {
	var s stats
	from := now().Add(-Window)
	for _, o := range list {
		if o.at.Before(from) {
			continue
		}
		s.total++
		if !o.ok {
			s.failed++
			s.last = o.msg
		}
	}
	return s
}

// ChannelProblem is a channel failing most of its requests.
type ChannelProblem struct {
	Channel string
	Total   int
	Failed  int
	Last    string
}

// ChannelProblems: channels with at least 10 requests in the window and at
// least half of them failed.
func ChannelProblems() []ChannelProblem {
	mu.Lock()
	defer mu.Unlock()
	var out []ChannelProblem
	for name, list := range byChannel {
		s := recent(list)
		if s.total >= 10 && s.failed*2 >= s.total {
			out = append(out, ChannelProblem{Channel: name, Total: s.total, Failed: s.failed, Last: s.last})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Channel < out[j].Channel })
	return out
}

// TakeQuotaErrors returns the channels whose account ran out of balance or
// quota since the last call, with the error.
func TakeQuotaErrors() map[string]string {
	mu.Lock()
	defer mu.Unlock()
	out := quota
	quota = map[string]string{}
	return out
}

// Model states shown in the model list.
const (
	StatusDown     = "down"     // most requests fail
	StatusUnstable = "unstable" // many requests fail
)

// ModelStatus: models with at least 5 requests in the window, "down" when
// at least 80% failed, "unstable" when at least 40%.
func ModelStatus() map[string]string {
	mu.Lock()
	defer mu.Unlock()
	out := map[string]string{}
	for model, list := range byModel {
		s := recent(list)
		if s.total < 5 {
			continue
		}
		switch {
		case s.failed*10 >= s.total*8:
			out[model] = StatusDown
		case s.failed*10 >= s.total*4:
			out[model] = StatusUnstable
		}
	}
	return out
}

// Reset clears everything (tests).
func Reset() { reset() }

func reset() {
	hourMu.Lock()
	pending = map[hourKey]*hourCount{}
	hourMu.Unlock()
	mu.Lock()
	defer mu.Unlock()
	byChannel = map[string][]outcome{}
	byModel = map[string][]outcome{}
	quota = map[string]string{}
}
