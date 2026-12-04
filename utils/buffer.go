package utils

import (
	"chat/globals"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"strings"
	"time"
)

type Charge interface {
	GetType() string
	GetModels() []string
	GetInput() float32
	GetOutput() float32
	SupportAnonymous() bool
	IsBilling() bool
	IsBillingType(t string) bool
	GetLimit() float32
}

type Buffer struct {
	Usage           globals.TokenUsage `json:"usage"`
	estimatedOutput int
	estimatedData   string
	estimateValid   bool
	estimatedAt     time.Time
	upstreamID      string                // the provider's id for this answer (19.104)
	upstreamModel   string                // the model the provider says answered
	Model           string                `json:"model"`
	Quota           float32               `json:"quota"`
	Data            string                `json:"data"`
	Latest          string                `json:"latest"`
	Cursor          int                   `json:"cursor"`
	Times           int                   `json:"times"`
	InputTokens     int                   `json:"input_tokens"`
	Images          Images                `json:"images"`
	ToolCalls       *globals.ToolCalls    `json:"tool_calls"`
	ToolCallsCursor int                   `json:"tool_calls_cursor"`
	FunctionCall    *globals.FunctionCall `json:"function_call"`
	StartTime       *time.Time            `json:"-"`
	fixedQuota      *float32
	// extraQuota: fees on top of the tokens (server tools such as web
	// search, priced per call), in points
	extraQuota float32
	// promptOnly: nothing came back, but the prompt the model read is
	// charged (the client hung up while it was thinking, 19.94)
	promptOnly bool
	// refusal: the category of a safeguard refusal (19.98, see Chunk)
	refusal      string
	Prompts      string `json:"prompts"`
	TokenName    string `json:"-"`
	Charge       Charge `json:"-"`
	VisionRecall bool   `json:"-"`
	// imageSeen: pictures already counted (a retry, or the next channel,
	// builds the request again and would count each picture again)
	imageSeen map[string]bool
	// finish: why the model stopped, as the upstream said ("length"...)
	finish string
}

func initInputToken(model string, history []globals.Message) int {
	if globals.IsVisionModel(model) {
		for _, message := range history {
			if message.Role == globals.User {
				content, _ := ExtractImages(message.Content, true)
				message.Content = content
			}
		}

		history = Each(history, func(message globals.Message) globals.Message {
			if message.Role == globals.User {
				raw, _ := ExtractImages(message.Content, true)
				return globals.Message{
					Role:         message.Role,
					Content:      raw,
					Name:         message.Name,
					FunctionCall: message.FunctionCall,
					ToolCalls:    message.ToolCalls,
					ToolCallId:   message.ToolCallId,
				}
			}

			return message
		})
	}

	return NumTokensFromMessages(history, model, false)
}

func NewBuffer(model string, history []globals.Message, charge Charge) *Buffer {
	token := initInputToken(model, history)

	return &Buffer{
		Model:           model,
		Quota:           CountInputQuota(charge, token),
		InputTokens:     token,
		Charge:          charge,
		FunctionCall:    nil,
		ToolCalls:       nil,
		ToolCallsCursor: 0,
		StartTime:       ToPtr(time.Now()),
	}
}

func (b *Buffer) GetCursor() int {
	return b.Cursor
}

func (b *Buffer) GetQuota() float32 {
	if b.fixedQuota != nil {
		return *b.fixedQuota
	}
	return b.quotaForOutput(b.CountOutputToken(false)) + b.extraQuota
}

// AddExtraUSD adds a fee the upstream charges per call (web search...) at
// the site's rate (UpstreamPointsPerUSD).
func (b *Buffer) AddExtraUSD(usd float64) {
	if usd > 0 {
		b.extraQuota += float32(usd * UpstreamPointsPerUSD)
	}
}

// RefusalCategory is the category of a safeguard refusal ("" when none).
func (b *Buffer) RefusalCategory() string { return b.refusal }

// ChargePrompt marks an empty buffer to be charged for its prompt (19.94).
func (b *Buffer) ChargePrompt() { b.promptOnly = true }

// PromptCharged: ChargePrompt was called and nothing came back since.
func (b *Buffer) PromptCharged() bool { return b.promptOnly && b.IsEmpty() }

// ExtraQuota is the per-call fees included in the quota.
func (b *Buffer) ExtraQuota() float32 { return b.extraQuota }

// PreviewQuota is only for in-progress UI updates. Never use it for debits.
func (b *Buffer) PreviewQuota() float32 {
	if b.fixedQuota != nil {
		return *b.fixedQuota
	}
	return b.quotaForOutput(b.CountOutputToken(true)) + b.extraQuota
}

// UpstreamPointsPerUSD turns an upstream's reported cost into points with
// the site's pricing rule: 12.72 CNY per official US dollar x 10 points/CNY
// (since version 19.18; it was 10.6). Monthly cards give 12 points per
// yuan, so card users pay 10.6 CNY per dollar, which keeps a 30% gross
// margin on a cost of 7 CNY per dollar after the 2.6% payment fee (7 / (1 -
// 0.30 - 0.026) = 10.39) even when every card point is used.
const UpstreamPointsPerUSD = 12.72 * 10

// setResultQuota bills a video by what the upstream reports: its cost when
// given, otherwise the seconds made at the model's per-second price (a
// times-billing price is per second for video models).
func (b *Buffer) setResultQuota(data *globals.Chunk) {
	var quota float32
	switch {
	case data.Cost != nil && *data.Cost > 0:
		quota = float32(*data.Cost * UpstreamPointsPerUSD)
	case data.Seconds != nil && *data.Seconds > 0 && b.Charge != nil && b.Charge.IsBillingType(globals.TimesBilling):
		quota = float32(*data.Seconds) * b.Charge.GetOutput()
	default:
		return
	}
	quota = float32(math.Round(float64(quota)*10000) / 10000)
	b.fixedQuota = &quota
}

func (b *Buffer) quotaForOutput(tokens int) float32 {
	inputMultiplier, outputMultiplier := b.getTokenBillingMultipliers()

	return b.Quota*inputMultiplier +
		CountOutputToken(
			b.Charge,
			tokens,
		)*outputMultiplier
}

func (b *Buffer) GetRecordQuota() float32 {
	if b.fixedQuota != nil {
		return *b.fixedQuota
	}
	inputMultiplier, outputMultiplier := b.getTokenBillingMultipliers()

	return b.Quota*inputMultiplier +
		CountOutputToken(
			b.Charge,
			b.CountOutputToken(false),
		)*outputMultiplier + b.extraQuota
}

// BillingMultipliers returns the long-context multipliers applied to this
// request (1, 1 when none apply).
func (b *Buffer) BillingMultipliers() (input float32, output float32) {
	return b.getTokenBillingMultipliers()
}

func (b *Buffer) getTokenBillingMultipliers() (
	input float32,
	output float32,
) {
	if !b.Charge.IsBillingType(globals.TokenBilling) {
		return 1, 1
	}

	return GetTokenBillingMultipliers(
		b.Model,
		b.InputTokens,
	)
}

func (b *Buffer) Write(data string) string {
	b.Data += data
	b.Cursor += len(data)
	b.Times++
	b.Latest = data

	return data
}

func (b *Buffer) WriteChunk(data *globals.Chunk) string {
	if data == nil {
		return ""
	}

	b.Write(data.Content)
	if data.Cost != nil || data.Seconds != nil {
		b.setResultQuota(data)
	}
	b.AddToolCalls(data.ToolCall)
	b.SetFunctionCall(data.FunctionCall)
	if data.Refusal != "" {
		b.refusal = data.Refusal
	}
	if data.Finish != "" {
		b.finish = data.Finish
	}
	b.SetUpstream(data.ResponseID, data.ResponseModel)
	b.Usage.Merge(data.Usage)
	if b.Usage.InputTokens != nil {
		b.SetInputTokens(*b.Usage.InputTokens)
		if b.Charge.IsBillingType(globals.TokenBilling) {
			// Claude prompt caching: price cache writes and hits with the
			// official multipliers (InputTokens stays the total for limits).
			b.Quota = BilledInputTokens(b.Model, b.Usage, *b.Usage.InputTokens) / 1000 * b.Charge.GetInput()
		}
	}

	return data.Content
}

// FinishReason is why the model stopped ("length", "content_filter"...),
// "" when the upstream did not say.
func (b *Buffer) FinishReason() string {
	return b.finish
}

func (b *Buffer) GetChunk() string {
	return b.Latest
}

func (b *Buffer) InitVisionRecall() {
	b.VisionRecall = true
}

func (b *Buffer) AddImage(image *Image) {
	if image == nil || b.VisionRecall {
		return
	}
	if image.Content != "" {
		sum := sha256.Sum256([]byte(image.Content))
		key := hex.EncodeToString(sum[:])
		if b.imageSeen[key] {
			return
		}
		if b.imageSeen == nil {
			b.imageSeen = map[string]bool{}
		}
		b.imageSeen[key] = true
	}

	b.Images = append(b.Images, *image)

	tokens := image.CountTokens(b.Model)
	b.InputTokens += tokens

	if b.Charge.IsBillingType(globals.TokenBilling) {
		b.Quota += float32(tokens) / 1000 * b.Charge.GetInput()
	}
}

func (b *Buffer) GetImages() Images {
	return b.Images
}

func (b *Buffer) SetToolCalls(toolCalls *globals.ToolCalls) {
	b.ToolCalls = toolCalls
}

func hitTool(
	tool globals.ToolCall,
	tools globals.ToolCalls,
) (int, *globals.ToolCall) {
	for i, t := range tools {
		if t.Id == tool.Id {
			return i, &t
		}
	}

	if len(tool.Type) == 0 && len(tool.Id) == 0 {
		length := len(tools)

		if length > 0 {
			return length - 1, &tools[length-1]
		}
	}

	return 0, nil
}

func appendTool(
	tool globals.ToolCall,
	chunk globals.ToolCall,
) string {
	from := ToString(tool.Function.Arguments)
	to := ToString(chunk.Function.Arguments)

	return from + to
}

func mixTools(
	source *globals.ToolCalls,
	target *globals.ToolCalls,
) *globals.ToolCalls {
	if source == nil {
		return target
	}

	tools := make(globals.ToolCalls, 0)
	arr := Collect[globals.ToolCall](*source, *target)

	for _, tool := range arr {
		idx, hit := hitTool(tool, tools)

		if hit != nil {
			tools[idx].Function.Arguments = appendTool(
				tools[idx],
				tool,
			)
			if len(tools[idx].ExtraContent) == 0 && len(tool.ExtraContent) > 0 {
				tools[idx].ExtraContent = tool.ExtraContent
			}
		} else {
			tools = append(tools, tool)
		}
	}

	return &tools
}

func (b *Buffer) AddToolCalls(toolCalls *globals.ToolCalls) {
	if toolCalls == nil {
		return
	}

	b.ToolCalls = mixTools(
		b.ToolCalls,
		toolCalls,
	)
}

func (b *Buffer) SetFunctionCall(
	functionCall *globals.FunctionCall,
) {
	if functionCall == nil {
		return
	}

	b.FunctionCall = functionCall
}

func (b *Buffer) GetToolCalls() *globals.ToolCalls {
	calls := b.ToolCalls
	b.ToolCalls = nil

	return calls
}

func (b *Buffer) GetFunctionCall() *globals.FunctionCall {
	return b.FunctionCall
}

func (b *Buffer) IsFunctionCalling() bool {
	return b.FunctionCall != nil || b.ToolCalls != nil
}

func (b *Buffer) IsEmpty() bool {
	return b.Cursor == 0 && !b.IsFunctionCalling()
}

func (b *Buffer) GetModel() string {
	return b.Model
}

func (b *Buffer) GetCharge() Charge {
	return b.Charge
}

func (b *Buffer) ToChargeInfo() string {
	switch b.Charge.GetType() {
	case globals.TokenBilling:
		return fmt.Sprintf(
			"input tokens: %0.4f quota / 1k tokens\n"+
				"output tokens: %0.4f quota / 1k tokens\n",
			b.Charge.GetInput(),
			b.Charge.GetOutput(),
		)

	case globals.TimesBilling:
		return fmt.Sprintf(
			"%f quota per request\n",
			b.Charge.GetLimit(),
		)

	case globals.NonBilling:
		return "no cost"
	}

	return ""
}

func (b *Buffer) SetPrompts(prompts interface{}) {
	b.Prompts = ToString(prompts)
}

func (b *Buffer) Read() string {
	return b.Data
}

func (b *Buffer) ReadBytes() []byte {
	return []byte(b.Data)
}

func (b *Buffer) ReadWithDefault(_default string) string {
	if b.IsEmpty() ||
		(len(strings.TrimSpace(b.Data)) == 0 &&
			!b.IsFunctionCalling()) {
		return _default
	}

	return b.Data
}

func (b *Buffer) ReadTimes() int {
	return b.Times
}

func (b *Buffer) SetInputTokens(tokens int) {
	b.InputTokens = tokens

	if b.Charge.IsBillingType(globals.TokenBilling) {
		// Quota stores the normal base input cost.
		// GetQuota applies the long-context multiplier later.
		b.Quota = CountInputQuota(
			b.Charge,
			tokens,
		)
	}
}

func (b *Buffer) CountInputToken() int {
	return b.InputTokens
}

func (b *Buffer) CountOutputToken(running bool) int {
	if b.Usage.OutputTokens != nil {
		return *b.Usage.OutputTokens
	}
	// Throttle previews, not final settlement/statistics. Re-tokenizing the
	// entire growing answer for every SSE event would slow long responses.
	if running && b.estimateValid && time.Since(b.estimatedAt) < time.Second {
		return b.estimatedOutput
	}
	// Never bill network chunks as tokens. Both statistics and debits use this
	// same fallback when the upstream did not supply a completed usage report.
	if !b.estimateValid || b.estimatedData != b.Data {
		// Inline base64 images (image models) are not text tokens; counting
		// them would turn one picture into hundreds of thousands of tokens.
		b.estimatedOutput = NumTokensFromResponse(StripInlineImageData(b.Read()), b.Model)
		b.estimatedData, b.estimateValid = b.Data, true
		b.estimatedAt = time.Now()
	}
	return b.estimatedOutput
}

func (b *Buffer) UsageSource() string {
	if b.fixedQuota != nil {
		return "upstream_cost" // a video billed by what the upstream charged
	}
	if b.Usage.InputTokens != nil && b.Usage.OutputTokens != nil {
		return "upstream"
	}
	if b.Usage.InputTokens != nil || b.Usage.OutputTokens != nil {
		return "mixed"
	}
	return "estimated"
}

func (b *Buffer) CountToken() int {
	return b.CountInputToken() +
		b.CountOutputToken(false)
}

func (b *Buffer) GetDuration() float32 {
	if b.StartTime == nil {
		return 0
	}

	return float32(
		time.Since(*b.StartTime).Seconds(),
	)
}

func (b *Buffer) GetStartTime() *time.Time {
	return b.StartTime
}

func (b *Buffer) GetPrompts() string {
	return b.Prompts
}

func (b *Buffer) GetTokenName() string {
	if len(b.TokenName) == 0 {
		return globals.WebTokenType
	}

	return b.TokenName
}

func (b *Buffer) SetTokenName(tokenName string) {
	b.TokenName = tokenName
}

func (b *Buffer) GetRecordPrompts() string {
	if !globals.AcceptPromptStore {
		return ""
	}

	return b.GetPrompts()
}

func (b *Buffer) GetRecordResponsePrompts() string {
	if !globals.AcceptPromptStore {
		return ""
	}

	return b.Read()
}

// SetUpstream keeps the id and model the provider answered with (19.104);
// the first ones given stay.
func (b *Buffer) SetUpstream(id, model string) {
	if id = strings.TrimSpace(id); id != "" && b.upstreamID == "" {
		b.upstreamID = Extract(id, 96, "")
	}
	if model = strings.TrimSpace(model); model != "" && b.upstreamModel == "" {
		b.upstreamModel = Extract(model, 120, "")
	}
}

// Upstream is the provider's id and model for this answer ("" when unknown).
func (b *Buffer) Upstream() (id, model string) {
	return b.upstreamID, b.upstreamModel
}
