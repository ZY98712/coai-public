package admin

import (
	"chat/addition/web"
	"chat/auth"
	"chat/channel"

	"github.com/gin-gonic/gin"
)

func Register(app *gin.RouterGroup) {
	channel.Register(app)

	app.GET("/admin/config/test/search", web.TestSearch)

	app.GET("/admin/analytics/info", InfoAPI)
	app.GET("/admin/analytics/model", ModelAnalysisAPI)
	app.GET("/admin/analytics/request", RequestAnalysisAPI)
	app.GET("/admin/analytics/billing", BillingAnalysisAPI)
	app.GET("/admin/analytics/error", ErrorAnalysisAPI)
	app.GET("/admin/analytics/user", UserTypeAnalysisAPI)
	app.GET("/admin/report/margin", MarginReportAPI)
	app.GET("/admin/report/sources", SourceReportAPI) // 19.103
	app.GET("/admin/report/fixed-costs", FixedCostListAPI)
	app.POST("/admin/report/fixed-costs", FixedCostSaveAPI)
	app.GET("/admin/report/gift/manual", ManualGiftListAPI)
	app.POST("/admin/report/gift/manual", ManualGiftCreateAPI)
	app.POST("/admin/report/gift/manual/delete", ManualGiftDeleteAPI)

	app.GET("/admin/invitation/list", InvitationPaginationAPI)
	app.POST("/admin/invitation/generate", GenerateInvitationAPI)
	app.POST("/admin/invitation/delete", DeleteInvitationAPI)

	app.GET("/admin/redeem/list", RedeemListAPI)
	app.POST("/admin/redeem/generate", GenerateRedeemAPI)
	app.POST("/admin/redeem/delete", DeleteRedeemAPI)

	app.GET("/admin/user/list", UserPaginationAPI)
	app.POST("/admin/user/quota", UserQuotaAPI)
	app.POST("/admin/user/subscription", UserSubscriptionAPI)
	app.POST("/admin/user/level", SubscriptionLevelAPI)
	app.POST("/admin/user/release", ReleaseUsageAPI)
	app.POST("/admin/user/password", UpdatePasswordAPI)
	app.POST("/admin/user/email", UpdateEmailAPI)
	app.POST("/admin/user/ban", BanAPI)
	app.POST("/admin/user/2fa-reset", ResetTwoFactorAPI)
	app.GET("/admin/user/usage", UserUsageAPI)
	app.GET("/admin/usage", auth.AdminUsageAPI)              // every account's usage (19.78)
	app.GET("/admin/usage/export", auth.AdminUsageExportAPI) // the same as CSV
	app.GET("/admin/user/moderation", UserModerationAPI)
	app.POST("/admin/user/admin", SetAdminAPI)
	app.POST("/admin/user/test", SetTestAccountAPI)
	app.POST("/admin/user/root", UpdateRootPasswordAPI)

	app.GET("/admin/risk/alerts", RiskAlertsAPI)
	app.GET("/admin/risk/unseen", RiskUnseenAPI)
	app.POST("/admin/risk/seen", RiskSeenAPI)
	app.GET("/admin/risk/config", RiskConfigAPI)
	app.POST("/admin/risk/config", RiskUpdateConfigAPI)
	app.GET("/admin/health", HealthAPI)       // 线路状态 (19.80)
	app.GET("/admin/probe", ProbeAPI)         // line check
	app.POST("/admin/probe", ProbeConfigAPI)  // line check settings
	app.POST("/admin/probe/run", ProbeRunAPI) // check now
	app.GET("/admin/security", SecurityAPI)
	app.POST("/admin/security", SecurityUpdateAPI)

	app.POST("/admin/market/update", UpdateMarketAPI)

	app.GET("/admin/logger/list", ListLoggerAPI)
	app.GET("/admin/logger/download", DownloadLoggerAPI)
	app.GET("/admin/logger/console", ConsoleLoggerAPI)
	app.POST("/admin/logger/delete", DeleteLoggerAPI)
}
