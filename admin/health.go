package admin

import (
	"chat/monitor"
	"chat/probe"
	"chat/utils"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

// The 线路状态 page (19.80): success and failure of each model and line by
// hour, and the scheduled line check.

// HealthAPI: GET /admin/health?hours=24 (1 to 720)
func HealthAPI(c *gin.Context) {
	hours, _ := strconv.Atoi(c.DefaultQuery("hours", "24"))
	if hours < 1 || hours > 720 {
		hours = 24
	}
	rows, series, err := monitor.Health(utils.GetDBFromContext(c), hours)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "rows": rows, "series": series, "hours": hours})
}

func probeState(c *gin.Context) gin.H {
	return gin.H{
		"status":   true,
		"config":   probe.Current(),
		"results":  probe.Results(),
		"last_run": probe.LastRun(),
		"cost_24h": probe.Cost(utils.GetDBFromContext(c)),
	}
}

// ProbeAPI: GET /admin/probe
func ProbeAPI(c *gin.Context) {
	c.JSON(http.StatusOK, probeState(c))
}

// ProbeConfigAPI: POST /admin/probe {"enabled": true, "interval": 15}
func ProbeConfigAPI(c *gin.Context) {
	var form probe.Config
	if err := c.ShouldBindJSON(&form); err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	if err := probe.Save(form); err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, probeState(c))
}

// ProbeRunAPI: POST /admin/probe/run — checks every line now.
func ProbeRunAPI(c *gin.Context) {
	probe.RunOnce(utils.GetDBFromContext(c))
	c.JSON(http.StatusOK, probeState(c))
}
