package globals

import (
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

const ChatMaxThread = 5
const AnonymousMaxThread = 1

// HttpMaxTimeout is the longest an upstream request may take, streaming
// included (60 minutes since 19.52: website answers have no length limit)
var HttpMaxTimeout = 60 * time.Minute

// InsecureSkipVerify turns off the certificate check for upstream HTTPS
// (config insecure_skip_verify, for self-signed private endpoints only;
// off by default since 19.52).
var InsecureSkipVerify = false

var AllowedOrigins []string

var DebugMode bool
var NotifyUrl = ""
var ArticlePermissionGroup []string
var GenerationPermissionGroup []string
var CacheAcceptedModels []string
var CacheAcceptedExpire int64
var CacheAcceptedSize int64
var AcceptImageStore bool
var AcceptPromptStore bool
var CloseRegistration bool
var CloseRelay bool

var SearchEndpoint string
var SearchCrop bool
var SearchCropLength int
var SearchEngines string    // e.g. "google,bing"
var SearchImageProxy string // e.g. "True", "False"
var SearchSafeSearch int    // e.g. 0: None, 1: Moderation, 2: Strict

func OriginIsAllowed(uri string) bool {
	if len(AllowedOrigins) == 0 {
		// If allowed origins is empty, allow all origins.
		return true
	}

	instance, _ := url.Parse(uri)
	if instance == nil {
		return false
	}

	if instance.Hostname() == "localhost" || instance.Scheme == "file" {
		return true
	}

	if strings.HasPrefix(instance.Host, "www.") {
		instance.Host = instance.Host[4:]
	}

	return in(instance.Host, AllowedOrigins)
}

func OriginIsOpen(c *gin.Context) bool {
	return strings.HasPrefix(c.Request.URL.Path, "/v1") ||
		strings.HasPrefix(c.Request.URL.Path, "/dashboard") ||
		strings.HasPrefix(c.Request.URL.Path, "/mj")
}

const (
	GPT3Turbo                    = "gpt-3.5-turbo"
	GPT3TurboInstruct            = "gpt-3.5-turbo-instruct"
	GPT3Turbo0613                = "gpt-3.5-turbo-0613"
	GPT3Turbo0301                = "gpt-3.5-turbo-0301"
	GPT3Turbo1106                = "gpt-3.5-turbo-1106"
	GPT3Turbo0125                = "gpt-3.5-turbo-0125"
	GPT3Turbo16k                 = "gpt-3.5-turbo-16k"
	GPT3Turbo16k0613             = "gpt-3.5-turbo-16k-0613"
	GPT3Turbo16k0301             = "gpt-3.5-turbo-16k-0301"
	GPT4                         = "gpt-4"
	GPT4All                      = "gpt-4-all"
	GPT4Vision                   = "gpt-4-v"
	GPT4Dalle                    = "gpt-4-dalle"
	GPT40314                     = "gpt-4-0314"
	GPT40613                     = "gpt-4-0613"
	GPT41106Preview              = "gpt-4-1106-preview"
	GPT40125Preview              = "gpt-4-0125-preview"
	GPT4TurboPreview             = "gpt-4-turbo-preview"
	GPT4VisionPreview            = "gpt-4-vision-preview"
	GPT4Turbo                    = "gpt-4-turbo"
	GPT4Turbo20240409            = "gpt-4-turbo-2024-04-09"
	GPT41106VisionPreview        = "gpt-4-1106-vision-preview"
	GPT432k                      = "gpt-4-32k"
	GPT432k0314                  = "gpt-4-32k-0314"
	GPT432k0613                  = "gpt-4-32k-0613"
	GPT4O                        = "gpt-4o"
	GPT4O20240513                = "gpt-4o-2024-05-13"
	GPTImage1                    = "gpt-image-1"
	Sora2                        = "sora-2"
	Dalle                        = "dalle"
	Dalle2                       = "dall-e-2"
	Dalle3                       = "dall-e-3"
	Claude1                      = "claude-1"
	Claude1100k                  = "claude-1.3"
	Claude2                      = "claude-1-100k"
	Claude2100k                  = "claude-2"
	Claude2200k                  = "claude-2.1"
	Claude3                      = "claude-3"
	ClaudeSlack                  = "claude-slack"
	SparkDeskLite                = "spark-desk-lite"
	SparkDeskPro                 = "spark-desk-pro"
	SparkDeskPro128K             = "spark-desk-pro-128k"
	SparkDeskMax                 = "spark-desk-max"
	SparkDeskMax32K              = "spark-desk-max-32k"
	SparkDeskV4Ultra             = "spark-desk-4.0-ultra"
	ChatBison001                 = "chat-bison-001"
	GeminiPro                    = "gemini-pro"
	GeminiProVision              = "gemini-pro-vision"
	Gemini15ProLatest            = "gemini-1.5-pro-latest"
	Gemini15FlashLatest          = "gemini-1.5-flash-latest"
	Gemini20ProExp               = "gemini-2.0-pro-exp-02-05"
	Gemini20Flash                = "gemini-2.0-flash"
	Gemini20FlashExp             = "gemini-2.0-flash-exp"
	Gemini20Flash001             = "gemini-2.0-flash-001"
	Gemini20FlashThinkingExp     = "gemini-2.0-flash-thinking-exp-01-21"
	Gemini20FlashLitePreview     = "gemini-2.0-flash-lite-preview-02-05"
	Gemini20FlashThinkingExp1219 = "gemini-2.0-flash-thinking-exp-1219"
	GeminiExp1206                = "gemini-exp-1206"
	GoogleImagen002              = "imagen-3.0-generate-002"
	BingCreative                 = "bing-creative"
	BingBalanced                 = "bing-balanced"
	BingPrecise                  = "bing-precise"
	ZhiPuChatGLM4                = "glm-4"
	ZhiPuChatGLM4Vision          = "glm-4v"
	ZhiPuChatGLM3Turbo           = "glm-3-turbo"
	ZhiPuChatGLMTurbo            = "zhipu-chatglm-turbo"
	ZhiPuChatGLMPro              = "zhipu-chatglm-pro"
	ZhiPuChatGLMStd              = "zhipu-chatglm-std"
	ZhiPuChatGLMLite             = "zhipu-chatglm-lite"
	QwenTurbo                    = "qwen-turbo"
	QwenPlus                     = "qwen-plus"
	QwenTurboNet                 = "qwen-turbo-net"
	QwenPlusNet                  = "qwen-plus-net"
	Midjourney                   = "midjourney"
	MidjourneyFast               = "midjourney-fast"
	MidjourneyTurbo              = "midjourney-turbo"
	Hunyuan                      = "hunyuan"
	GPT360V9                     = "360-gpt-v9"
	Baichuan53B                  = "baichuan-53b"
	SkylarkLite                  = "skylark-lite-public"
	SkylarkPlus                  = "skylark-plus-public"
	SkylarkPro                   = "skylark-pro-public"
	SkylarkChat                  = "skylark-chat"
	DeepseekV3                   = "deepseek-chat"
	DeepseekR1                   = "deepseek-reasoner"
)

// OpenAIDalleModels are matched by substring (see in): "gpt-image" covers
// gpt-image-2, gpt-image-2.5-*/2.6-* and later; "grok-imagine" covers xAI's
// image models served through an OpenAI-compatible channel.
var OpenAIDalleModels = []string{
	Dalle,
	Dalle2,
	Dalle3,
	GPTImage1,
	"gpt-image",
	"chatgpt-image",
	"grok-imagine",
}

var GoogleImagenModels = []string{
	GoogleImagen002,
}

var VisionModels = []string{
	// OpenAI
	GPT4VisionPreview,
	GPT41106VisionPreview,
	GPT4Turbo,
	GPT4Turbo20240409,
	GPT4O,
	GPT4O20240513,

	// GPT-5.6
	"gpt-5.6",
	"gpt-5.6-sol",
	"gpt-5.6-terra",
	"gpt-5.6-luna",

	// GPT-6 and GPT-6.1 (Sol, Luna, Terra, Astra): text and image input per
	// the OpenAI model pages.
	"gpt-6",

	// Google Gemini (Gemini 3 and 4 read images, audio and video)
	"gemini-3",
	"gemini-4",
	GeminiProVision,
	Gemini15ProLatest,
	Gemini15FlashLatest,

	// Anthropic Claude: every Claude 3 and later model reads images; whole
	// families, so a new version (claude-sonnet-6...) is not missed
	Claude3,
	"claude-opus-",
	"claude-sonnet-",
	"claude-haiku-",
	"claude-fable-",
	"claude-mythos-",

	// xAI Grok 4 models: jpg/png image input per the xAI model pages.
	"grok-4",

	// next generations (same families)
	"gpt-7",
	"gemini-5",

	// ChatGLM
	ZhiPuChatGLM4Vision,
}

var VisionSkipModels = []string{
	GPT4TurboPreview,
}

var VideoModels = []string{
	Sora2,
	"grok-imagine-video", // xAI: grok-imagine-video, -1.5, -1.5-lite
}

func in(value string, slice []string) bool {
	for _, item := range slice {
		if item == value || strings.Contains(value, item) {
			return true
		}
	}

	return false
}

func IsOpenAIDalleModel(model string) bool {
	// Use image generation API if the model is in DALL-E models.
	return in(model, OpenAIDalleModels) &&
		!strings.Contains(model, "gpt-4-dalle")
}

func IsGoogleImagenModel(model string) bool {
	// Use Google Imagen API if the model is in Imagen models.
	return in(model, GoogleImagenModels)
}

func IsVisionModel(model string) bool {
	return in(model, VisionModels) &&
		!in(model, VisionSkipModels)
}

// IsImageEditModel reports image models that can take earlier images as
// input (OpenAI GPT image models, through the image edits API).
func IsImageEditModel(model string) bool {
	m := strings.ToLower(model)
	return strings.Contains(m, "gpt-image") || strings.Contains(m, "chatgpt-image")
}

// CarriedImageNote precedes an image generated earlier in the conversation
// that is attached to a later user message so the model can see it.
const CarriedImageNote = "[An image generated earlier in this conversation is attached]"

func IsVideoModel(model string) bool {
	return in(model, VideoModels)
}

// IsReasoningModel reports models that reason before answering and bill the
// reasoning as output: OpenAI o-series, GPT-5 and GPT-6 families, Grok 4,
// Gemini 3 / 4, and Claude 5 / Fable / Mythos (adaptive thinking is on by
// default on these Claude models; their thinking counts against max_tokens).
func IsReasoningModel(model string) bool {
	m := strings.ToLower(model)
	for _, prefix := range []string{"o1", "o3", "o4", "gpt-5", "gpt-6", "gpt-7", "grok-4", "grok-5", "gemini-3", "gemini-4", "gemini-5",
		"claude-fable-", "claude-mythos-"} {
		if strings.HasPrefix(m, prefix) {
			return true
		}
	}
	return ClaudeGeneration(m) >= 5
}

// ClaudeGeneration is the major version of a Claude model id
// (claude-sonnet-5-5 → 5, claude-opus-4-8 → 4, claude-3-5-haiku → 3), 0
// when it is not one. Rules by generation keep working for new versions.
func ClaudeGeneration(model string) int {
	m := claudeGeneration.FindStringSubmatch(strings.ToLower(strings.TrimSpace(model)))
	if m == nil {
		return 0
	}
	n := 0
	for _, c := range m[1] + m[2] {
		n = n*10 + int(c-'0')
	}
	return n
}

var claudeGeneration = regexp.MustCompile(`^claude-(?:(?:opus|sonnet|haiku)-(\d+)|(\d+)-)`)
