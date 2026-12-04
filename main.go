package main

import (
	"chat/adapter"
	"chat/addition"
	"chat/admin"
	"chat/affiliate"
	"chat/auth"
	"chat/channel"
	"chat/cli"
	"chat/connection"
	"chat/gift"
	"chat/globals"
	"chat/manager"
	"chat/manager/conversation"
	"chat/memory"
	"chat/middleware"
	"chat/monitor"
	"chat/notice"
	"chat/payment"
	"chat/probe"
	"chat/risk"
	"chat/saving"
	"chat/utils"
	"context"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func readCorsOrigins() {
	origins := viper.GetStringSlice("allow_origins")
	if len(origins) > 0 {
		globals.AllowedOrigins = utils.Each(origins, func(origin string) string {
			// remove protocol and trailing slash
			// e.g. https://chatnio.net/ -> chatnio.net

			if host, err := url.Parse(origin); err == nil {
				return host.Host
			}

			return origin
		})
	}
}

func registerApiRouter(engine *gin.Engine) {
	var app *gin.RouterGroup
	if !viper.GetBool("serve_static") {
		app = engine.Group("")
	} else {
		app = engine.Group("/api")
	}

	app.GET("/health", healthAPI)
	app.GET("/models/status", modelStatusAPI)
	app.POST("/csp-report", utils.CSPReportAPI) // the pages' security policy reports (19.77)

	{
		auth.Register(app)
		admin.Register(app)
		adapter.Register(app)
		manager.Register(app)
		addition.Register(app)
		conversation.Register(app)
		payment.Register(app)
		affiliate.Register(app)
		memory.Register(app)
		saving.Register(app)
		notice.Register(app)
	}
}

func main() {
	utils.ReadConf()
	admin.InitInstance()
	channel.InitManager()

	if cli.Run() {
		return
	}

	app := utils.NewEngine()
	worker := middleware.RegisterMiddleware(app)
	defer worker()

	utils.RegisterStaticRoute(app)
	registerApiRouter(app)
	readCorsOrigins()

	// Give back the points held by requests the last run did not finish.
	auth.RefundLeftoverHolds(connection.DB)
	// Risk control (19.57): API access for accounts that paid, the alert
	// table, and the spending watch.
	auth.InitAPIUnlock(connection.DB)
	// Privacy consent records (19.58).
	auth.CreatePrivacyTable(connection.DB)
	// Two-step verification (19.61).
	auth.CreateTwoFactorTable(connection.DB)
	// Upstream cost nobody was charged for, for the margin report (19.63).
	auth.CreateLossTable(connection.DB)
	gift.CreateTable(connection.DB)
	// Backup lines for Claude: each account's choice (19.64).
	auth.CreateRouteTable(connection.DB)
	// Monthly card extensions for outages (19.59).
	payment.CreatePlanExtensionTable(connection.DB)
	risk.CreateTables(connection.DB)
	// hourly outcomes per model and line, for the admin 线路状态 page (19.80)
	monitor.CreateTables(connection.DB)
	// the scheduled line check, when the admin turned it on (19.80)
	go probe.Run(connection.DB)
	go risk.RunSpendWatch(connection.DB)
	// Site alerts (19.61): failing providers, provider balance, payments, disk.
	go risk.RunSystemWatch(connection.DB)
	// Reminder emails (19.61): low balance, monthly card ending.
	notice.CreateTable(connection.DB)
	go notice.Run(connection.DB)
	// Warn about the default root password or a short secret.
	go auth.WarnWeakSetup(connection.DB)
	// Shared links made the old (guessable) way get random names.
	go conversation.MigrateSharingHashes(connection.DB)
	// Delete old conversations for users who turned it on (19.105).
	go conversation.RunRetention(connection.DB)
	// Follow video jobs left unfinished by a restart.
	go manager.ResumeVideoJobs(connection.DB, connection.Cache)
	// Take back the unused points of monthly cards that have ended.
	go payment.RunPlanWorker(connection.DB)
	go channel.ChargeInstance.WatchPriceChanges()

	// Same as app.Run, with the doubled-/v1 fix applied before routing.
	addr := fmt.Sprintf(":%s", viper.GetString("server.port"))
	server := &http.Server{Addr: addr, Handler: utils.PathNormalizer(app.Handler())}
	go shutdownOnSignal(server)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		panic(err)
	}
	<-shutdownDone
}

var shutdownDone = make(chan struct{})

// shutdownOnSignal stops taking requests when the container is stopped
// (docker stop sends SIGTERM and kills the program 10 seconds later) and
// gives the running answers up to 8 seconds to finish and be billed. Holds
// of answers cut off after that are given back at the next start.
func shutdownOnSignal(server *http.Server) {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT)
	<-signals
	globals.Info(fmt.Sprintf("[service] stopping: waiting for %d running request(s) holding points", auth.ActiveHolds()))
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	_ = server.Shutdown(ctx)
	if deadline, ok := ctx.Deadline(); ok {
		if !auth.WaitForHolds(time.Until(deadline)) {
			globals.Warn(fmt.Sprintf("[service] stopped with %d request(s) still running; their holds are given back at the next start", auth.ActiveHolds()))
		}
	}
	close(shutdownDone)
}
