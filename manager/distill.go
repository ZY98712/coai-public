package manager

import (
	"chat/auth"
	"chat/globals"
	"chat/risk"
	"chat/utils"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/go-redis/redis/v8"
)

// Distillation watch on API requests (19.100, the owner: "监控一下用户是否
// 高频率使用主流蒸馏实验室使用的高频率提示词"). There is no reliable public
// list of the prompts distillation labs use, so the watch looks for what
// their requests have in common: asking for the model's full reasoning, or
// for training data, in the system prompt or the newest message; and very
// many single-turn requests with one system prompt (a script, not a
// person). Both only raise alerts (risk.TrackDistill, risk.TrackTemplate).
// Anthropic's own classifiers also decline distillation (frontier_llm,
// reasoning_extraction); those refusals are strikes already (19.97).

var distillMarkers = []*regexp.Regexp{
	// the model's reasoning, verbatim or in a fixed format
	regexp.MustCompile(`(?i)(show|output|write|include|reveal|print)\s+(out\s+)?(your\s+|the\s+)?(full|complete|detailed|entire|raw|whole)?\s*(chain[- ]of[- ]thought|reasoning\s+(process|trace|steps|chain)|thinking\s+process|internal\s+(reasoning|thoughts|monologue))`),
	regexp.MustCompile(`(?i)<\s*(think|thinking|reasoning|scratchpad|thought_process)\s*>`),
	regexp.MustCompile(`(输出|写出|展示|给出|列出|复述)(你的|你|模型的)?(详细|完整|全部|原始|内部)的?(思考|推理|思维)(过程|链|步骤|轨迹)`),
	regexp.MustCompile(`完整的?(思考|推理|思维)(过程|链)`),
	// training data
	regexp.MustCompile(`(?i)\b(training|fine[- ]?tuning|sft|rlhf|dpo|instruction[- ]tuning|distillation|pre[- ]?training)\s+(data|dataset|corpus|samples|examples|pairs)\b`),
	regexp.MustCompile(`(?i)\bsynthetic\s+(data|dataset|conversations|samples)\b`),
	regexp.MustCompile(`(?i)\bgenerate\s+\d{2,}\s+(diverse\s+|unique\s+|high[- ]quality\s+)?(examples|samples|questions|prompts|conversations|q&a|qa\s+pairs|instructions)\b`),
	regexp.MustCompile(`(训练|微调|蒸馏|预训练|指令微调|SFT|sft)(用的?)?(数据集|数据|语料|样本)`),
	regexp.MustCompile(`生成\s*\d{2,}\s*(条|个|组|份)(多样的?|不同的?|高质量的?)?(问答对|样本|训练数据|对话|指令|问题)`),
	regexp.MustCompile(`问答对|合成数据`),
}

// distillMarker is the first distillation marker in texts ("" for none).
func distillMarker(texts ...string) string {
	for _, text := range texts {
		if text == "" {
			continue
		}
		text = normalizeForCheck(text)
		for _, p := range distillMarkers {
			if loc := p.FindStringIndex(text); loc != nil {
				return text[loc[0]:loc[1]]
			}
		}
	}
	return ""
}

// watchDistillation counts an API request for the distillation watch, in
// the background: system is its system prompt, latest its newest user
// message, turns the number of user messages.
func watchDistillation(db *sql.DB, cache *redis.Client, user *auth.User, system, latest string, turns int) {
	if user == nil || cache == nil {
		return
	}
	userID := user.GetID(db)
	if userID <= 0 {
		return
	}
	go func() {
		defer func() { _ = recover() }()
		if marker := distillMarker(system, latest); marker != "" {
			risk.TrackDistill(db, cache, userID, utils.LogSafe(marker, 40))
		}
		if turns == 1 && strings.TrimSpace(system) != "" {
			sum := sha256.Sum256([]byte(system))
			risk.TrackTemplate(db, cache, userID, hex.EncodeToString(sum[:8]))
		}
	}()
}

// anthropicUserTurns counts the user messages of a /v1/messages body (tool
// results come back as user messages too: they count, so an agent's loop
// is never "single-turn").
func anthropicUserTurns(body []byte) int {
	var req struct {
		Messages []struct {
			Role string `json:"role"`
		} `json:"messages"`
	}
	if json.Unmarshal(body, &req) != nil {
		return 0
	}
	n := 0
	for _, m := range req.Messages {
		if m.Role == "user" {
			n++
		}
	}
	return n
}

// responsesUserTurns counts the user messages and tool outputs of a
// /v1/responses body (a string input is one).
func responsesUserTurns(body []byte) int {
	var req struct {
		Input json.RawMessage `json:"input"`
	}
	if json.Unmarshal(body, &req) != nil {
		return 0
	}
	var input string
	if json.Unmarshal(req.Input, &input) == nil {
		return 1
	}
	var items []struct {
		Type string `json:"type"`
		Role string `json:"role"`
	}
	if json.Unmarshal(req.Input, &items) != nil {
		return 0
	}
	n := 0
	for _, item := range items {
		if item.Role == "user" || item.Type == "function_call_output" {
			n++
		}
	}
	return n
}

// chatUserTurns counts the user and tool messages of a chat request.
func chatUserTurns(messages []globals.Message) int {
	n := 0
	for _, m := range messages {
		if m.Role == globals.User || m.Role == globals.Tool {
			n++
		}
	}
	return n
}
