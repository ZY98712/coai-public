package manager

import (
	"chat/manager/broadcast"

	"github.com/gin-gonic/gin"
)

func Register(app *gin.RouterGroup) {
	app.GET("/chat", ChatAPI)
	app.POST("/audio/transcribe", WebTranscribeAPI)
	app.POST("/audio/speech", WebSpeechAPI)
	app.GET("/knowledge/list", KnowledgeListAPI)
	app.POST("/knowledge/add", KnowledgeAddAPI)
	app.POST("/knowledge/delete", KnowledgeDeleteAPI)
	app.GET("/v1/models", ModelAPI)
	app.GET("/v1/market", MarketAPI)
	app.GET("/v1/charge", ChargeAPI)
	app.GET("/v1/plans", PlanAPI)
	app.GET("/dashboard/billing/usage", GetBillingUsage)
	app.GET("/dashboard/billing/subscription", GetSubscription)
	app.POST("/v1/chat/completions", ChatRelayAPI)
	app.POST("/v1/messages", MessagesRelayAPI)
	app.POST("/v1/messages/count_tokens", CountTokensRelayAPI)
	app.POST("/v1/responses", ResponsesRelayAPI)
	app.POST("/v1/responses/compact", ResponsesCompactRelayAPI)
	app.POST("/v1/embeddings", EmbeddingsRelayAPI)
	app.POST("/v1/audio/transcriptions", TranscriptionsRelayAPI)
	app.POST("/v1/audio/speech", SpeechRelayAPI)
	app.GET("/v1/realtime", RealtimeRelayAPI)
	app.GET("/realtime", RealtimeWebAPI)
	app.GET("/realtime/models", RealtimeModelsAPI)
	app.GET("/admin/voice/check", VoiceCheckAPI)
	app.POST("/v1/images/generations", ImagesRelayAPI)
	app.POST("/v1/images/edits", ImagesEditsRelayAPI)
	app.POST("/v1/videos", VideosRelayAPI)
	app.GET("/v1/videos/:id/content", VideosContentRelayAPI)
	app.GET("/v1/videos/:id", VideoStatusAPI)
	app.POST("/v1/mcp", MCPAPI)
	app.GET("/v1/mcp", MCPGetAPI)
	// Gemini API format for Gemini CLI, Antigravity and GenAI SDKs (19.108)
	app.GET("/v1beta/models", GeminiModelsAPI)
	app.GET("/v1beta/models/:action", GeminiModelAPI)
	app.POST("/v1beta/models/:action", GeminiNativeAPI)
	app.POST("/v1/models/:action", GeminiNativeAPI)

	broadcast.Register(app)
}
