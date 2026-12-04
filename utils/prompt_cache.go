package utils

import (
	"crypto/sha256"
	"encoding/hex"
	"sync"
	"time"
)

// Prompt caching costs extra the first time a prefix is written (Claude
// 1.25x for five minutes) and saves 90-95% each time it is read again. It
// only pays when the same prefix comes back soon, so the relay caches a
// system prompt or a conversation only once it has seen it recently: the
// next turn of a conversation within five minutes, or the same long system
// prompt again. A client that trims old messages (a sliding window)
// changes the start of the conversation every turn and is never marked.

const promptSeenTTL = 5 * time.Minute
const promptSeenMax = 100000

var (
	promptSeenMu sync.Mutex
	promptSeen   = map[string]time.Time{}
	promptNow    = time.Now // replaced in tests
)

// PromptKey hashes the parts that identify a prompt prefix.
func PromptKey(parts ...string) string {
	h := sha256.New()
	for _, part := range parts {
		h.Write([]byte(part))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:32]
}

// SeenPrompt records key and reports whether it was seen in the last five
// minutes.
func SeenPrompt(key string) bool {
	gap, ok := SeenPromptGap(key)
	return ok && gap <= promptSeenTTL
}

// Long cache: a prompt that comes back after a pause of 5 to 60 minutes is
// cached for an hour from then on (an hour-long write costs 2x instead of
// 1.25x, and later pauses within the hour read it at 5-10%), for users who
// allow it.
const (
	PromptShortTTL = promptSeenTTL
	PromptLongTTL  = time.Hour
)

var (
	longCacheMu sync.Mutex
	longCache   = map[string]time.Time{} // key -> until
)

// LongCacheFor decides whether a request writes an hour-long cache: once its
// prompt came back after a pause of 5-60 minutes, for the next hour.
func LongCacheFor(key string, gap time.Duration, seen bool) bool {
	now := promptNow()
	longCacheMu.Lock()
	defer longCacheMu.Unlock()
	if seen && gap > PromptShortTTL && gap <= PromptLongTTL {
		longCache[key] = now.Add(PromptLongTTL)
		if len(longCache) > promptSeenMax {
			for k, until := range longCache {
				if now.After(until) {
					delete(longCache, k)
				}
			}
		}
		return true
	}
	until, ok := longCache[key]
	return ok && now.Before(until)
}

// SeenPromptGap records key and returns how long ago it was last seen
// (ok=false when it was not seen in the last hour).
func SeenPromptGap(key string) (time.Duration, bool) {
	now := promptNow()
	promptSeenMu.Lock()
	defer promptSeenMu.Unlock()
	last, ok := promptSeen[key]
	promptSeen[key] = now
	if len(promptSeen) > promptSeenMax {
		for k, t := range promptSeen {
			if now.Sub(t) > PromptLongTTL {
				delete(promptSeen, k)
			}
		}
		if len(promptSeen) > promptSeenMax { // still full: start over
			promptSeen = map[string]time.Time{key: now}
		}
	}
	if !ok || now.Sub(last) > PromptLongTTL {
		return 0, false
	}
	return now.Sub(last), true
}
