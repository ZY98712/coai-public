package main

import (
	"chat/monitor"
	"chat/utils"
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// healthAPI is for outside uptime monitors (19.61): 200 when the database
// and Redis answer, 503 otherwise. It says nothing more than that.
func healthAPI(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
	defer cancel()
	dbOK, cacheOK := false, false
	if db := utils.GetDBFromContext(c); db != nil {
		dbOK = db.PingContext(ctx) == nil
	}
	if cache := utils.GetCacheFromContext(c); cache != nil {
		cacheOK = cache.Ping(ctx).Err() == nil
	}
	c.Header("Cache-Control", "no-store")
	if dbOK && cacheOK {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
		return
	}
	c.JSON(http.StatusServiceUnavailable, gin.H{"status": "down", "database": dbOK, "redis": cacheOK})
}

// modelStatusAPI: models failing most of their requests in the last 10
// minutes ("down" or "unstable"), for the mark in the model list (19.61).
func modelStatusAPI(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"status": true, "data": monitor.ModelStatus()})
}
