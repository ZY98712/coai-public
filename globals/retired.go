package globals

import (
	"fmt"
	"strings"
	"time"
)

// Models OpenAI has shut down or announced to shut down, with the date and
// the replacement it recommends, from
// https://developers.openai.com/api/docs/deprecations (checked 2026-11-16).
// From the shutdown date on, a model is hidden from the model lists and a
// request for it gets an error naming the replacement, even if a channel or
// price still lists it. Future dates take effect on their own.
//
// The site also delists older versions whose newer version costs the same
// or less (bySite): they behave the same way, with a message that says the
// site, not the vendor, stopped offering them.
type retiredModel struct {
	shutdown    string // YYYY-MM-DD
	replacement string
	bySite      bool
}

var retiredModels = map[string]retiredModel{}

func retire(shutdown, replacement string, models ...string) {
	for _, m := range models {
		retiredModels[m] = retiredModel{shutdown: shutdown, replacement: replacement}
	}
}

func delist(date, replacement string, models ...string) {
	for _, m := range models {
		retiredModels[m] = retiredModel{shutdown: date, replacement: replacement, bySite: true}
	}
}

func init() {
	retire("2024-09-13", "gpt-3.5-turbo", "gpt-3.5-turbo-0613", "gpt-3.5-turbo-16k-0613", "gpt-3.5-turbo-0301")
	retire("2024-12-06", "gpt-4o", "gpt-4-vision-preview", "gpt-4-1106-vision-preview")
	retire("2025-06-06", "gpt-4o", "gpt-4-32k", "gpt-4-32k-0613", "gpt-4-32k-0314")
	retire("2025-07-14", "gpt-4.1", "gpt-4.5-preview")
	retire("2026-02-17", "gpt-5.1-chat-latest", "chatgpt-4o-latest")
	retire("2026-03-26", "gpt-5", "gpt-4-0314", "gpt-4-0125-preview", "gpt-4-turbo-preview")
	retire("2026-09-24", "", "sora-2", "sora-2-pro", "sora-2-2025-10-06", "sora-2-2025-12-08", "sora-2-pro-2025-10-06")
	retire("2026-09-28", "gpt-5.6-terra", "gpt-3.5-turbo-instruct", "gpt-3.5-turbo-1106")
	retire("2026-10-23", "gpt-5.6-sol", "gpt-4", "gpt-4-0613", "gpt-4-1106-preview",
		"gpt-4-turbo", "gpt-4-turbo-2024-04-09", "gpt-4o-2024-05-13")
	retire("2026-10-23", "gpt-5.6-luna", "gpt-4.1-nano", "gpt-4.1-nano-2025-04-14")
	retire("2026-10-23", "gpt-5.6-terra", "gpt-3.5-turbo", "gpt-3.5-turbo-0125")
	// GPT-4o, GPT-4o mini, GPT-4.1 and GPT-4.1 mini: every snapshot shuts down
	// on this date, so the names without a date stop working too.
	retire("2027-01-14", "gpt-6-luna", "gpt-4o", "gpt-4o-2024-08-06", "gpt-4o-2024-11-20",
		"gpt-4o-mini", "gpt-4o-mini-2024-07-18", "gpt-4.1", "gpt-4.1-2025-04-14",
		"gpt-4.1-mini", "gpt-4.1-mini-2025-04-14")

	// Delisted by the site (version 19.19): each newer version costs the
	// same or less, so the older one is only a worse choice.
	// Audio models OpenAI shuts down (deprecations page, read 2026-11-22).
	// The text-to-speech replacement OpenAI names is gpt-realtime-2.1-mini,
	// a Realtime model that does not work on /v1/audio/speech (the website
	// reads aloud with it through a Realtime session); the speech endpoint
	// itself has no replacement model.
	retire("2027-01-06", "", "tts-1", "tts-1-1106", "tts-1-hd", "tts-1-hd-1106",
		"gpt-4o-mini-tts", "gpt-4o-mini-tts-2025-03-20", "gpt-4o-mini-tts-2025-12-15")
	retire("2027-02-26", "gpt-transcribe", "whisper-1", "gpt-4o-transcribe", "gpt-4o-transcribe-diarize",
		"gpt-4o-mini-transcribe", "gpt-4o-mini-transcribe-2025-03-20", "gpt-4o-mini-transcribe-2025-12-15")
	retire("2027-01-20", "gpt-realtime-2.1", "gpt-realtime")
	retire("2027-01-20", "gpt-realtime-2.1-mini", "gpt-realtime-mini")

	delist("2026-11-18", "gpt-6.2-sol", "gpt-6-sol", "gpt-6.1-sol", "gpt-5.6-sol")
	delist("2026-11-18", "gpt-6.2-astra", "gpt-6-astra")
	delist("2026-11-18", "gpt-6.1-terra", "gpt-5.6-terra")
	delist("2026-11-18", "gpt-6-luna", "gpt-5.6-luna", "gpt-4o-mini", "gpt-4o-mini-2024-07-18")
	delist("2026-11-18", "claude-sonnet-5-5", "claude-sonnet-5")
	delist("2026-11-18", "claude-opus-5-5", "claude-opus-5")
	delist("2026-11-18", "claude-fable-5-2", "claude-fable-5-1")
	delist("2026-11-18", "claude-haiku-5-5", "claude-haiku-4-5", "claude-haiku-4-5-20251001")
}

// activeRetirement reads a model's entry if it is in effect at now.
func activeRetirement(model string, now time.Time) (retiredModel, bool) {
	r, ok := retiredModels[strings.ToLower(strings.TrimSpace(model))]
	if !ok || now.UTC().Format("2006-01-02") < r.shutdown {
		return retiredModel{}, false
	}
	return r, true
}

// currentReplacement follows replacements that were retired or delisted
// since (OpenAI's advice for gpt-4 is gpt-5.6-sol, which the site now
// replaces with gpt-6.2-sol), so the advice names a model that works.
func currentReplacement(replacement string, now time.Time) string {
	for i := 0; i < 5 && replacement != ""; i++ {
		next, ok := activeRetirement(replacement, now)
		if !ok || next.replacement == "" {
			break
		}
		replacement = next.replacement
	}
	return replacement
}

// RetiredModel reports whether model has been shut down by now, with the
// shutdown date and the recommended replacement.
func RetiredModel(model string, now time.Time) (shutdown, replacement string, retired bool) {
	r, ok := activeRetirement(model, now)
	if !ok {
		return "", "", false
	}
	return r.shutdown, currentReplacement(r.replacement, now), true
}

// DelistedBySite reports a model the site stopped offering (not the vendor).
func DelistedBySite(model string, now time.Time) bool {
	r, ok := activeRetirement(model, now)
	return ok && r.bySite
}

// IsRetiredModel reports whether model has been shut down.
func IsRetiredModel(model string) bool {
	_, _, retired := RetiredModel(model, time.Now())
	return retired
}

// CheckRetiredModel returns an error for a model that has been shut down.
func CheckRetiredModel(model string) error {
	now := time.Now()
	shutdown, replacement, retired := RetiredModel(model, now)
	if !retired {
		return nil
	}
	if DelistedBySite(model, now) {
		return fmt.Errorf("model %s is no longer offered on this site; please use %s instead, a newer version at the same or a lower price (模型 %s 已在本站下架，请改用 %s：新版本，价格相同或更低)",
			model, replacement, model, replacement)
	}
	if replacement == "" {
		return fmt.Errorf("model %s was retired by OpenAI on %s with no replacement (模型 %s 已于 %s 被 OpenAI 停用，没有替代模型)",
			model, shutdown, model, shutdown)
	}
	return fmt.Errorf("model %s was retired by OpenAI on %s; please use %s instead (模型 %s 已于 %s 被 OpenAI 停用，请改用 %s)",
		model, shutdown, replacement, model, shutdown, replacement)
}
