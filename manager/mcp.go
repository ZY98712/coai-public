package manager

import (
	"chat/auth"
	"chat/globals"
	"chat/utils"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// A small MCP server (Streamable HTTP, JSON responses, stateless) at
// /v1/mcp, so Claude Code and other MCP clients can make videos with an API
// key:
//
//	claude mcp add --transport http zmind https://<site>/v1/mcp --header "Authorization: Bearer sk-..."
//
// Tools: generate_video starts a background job (/v1/videos) and returns
// its id at once; get_video_status reports progress and, when done, a
// signed link. Videos are billed to the key's account.

var mcpProtocolVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

const mcpDefaultVideoModel = "grok-imagine-video-1.5-lite"

type mcpRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type mcpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type mcpResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  interface{}     `json:"result,omitempty"`
	Error   *mcpError       `json:"error,omitempty"`
}

func mcpText(text string, isError bool) map[string]interface{} {
	return map[string]interface{}{
		"content": []map[string]string{{"type": "text", "text": text}},
		"isError": isError,
	}
}

var mcpTools = []map[string]interface{}{
	{
		"name":  "generate_video",
		"title": "Generate a video",
		"description": "Start generating a short video (1-15 seconds, with sound) with xAI Grok Imagine. " +
			"Returns a job id at once; a video usually takes 1-3 minutes. Then call get_video_status with the job id " +
			"about every 30 seconds until it is completed, and give the user the video link. " +
			"Each video is charged to the user's account by length and resolution.",
		"inputSchema": map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"prompt":       map[string]interface{}{"type": "string", "description": "What the video shows, in any language."},
				"model":        map[string]interface{}{"type": "string", "enum": []string{"grok-imagine-video-1.5-lite", "grok-imagine-video", "grok-imagine-video-1.5"}, "description": "1.5-lite is cheapest (default); 1.5 is best."},
				"seconds":      map[string]interface{}{"type": "integer", "minimum": 1, "maximum": 15, "description": "Length in seconds (default 6)."},
				"resolution":   map[string]interface{}{"type": "string", "enum": []string{"480p", "720p", "1080p"}, "description": "Default 720p; grok-imagine-video goes up to 720p."},
				"aspect_ratio": map[string]interface{}{"type": "string", "enum": []string{"16:9", "9:16", "1:1", "4:3", "3:4", "3:2", "2:3"}, "description": "Default 16:9."},
				"image_url":    map[string]interface{}{"type": "string", "description": "Optional https URL (or data URL) of an image to animate as the first frame."},
			},
			"required": []string{"prompt"},
		},
	},
	{
		"name":        "get_video_status",
		"title":       "Check a video",
		"description": "Check a video job started by generate_video. Returns its progress, or the video link when it is completed.",
		"inputSchema": map[string]interface{}{
			"type":       "object",
			"properties": map[string]interface{}{"job_id": map[string]interface{}{"type": "string", "description": "The id returned by generate_video."}},
			"required":   []string{"job_id"},
		},
	},
}

// MCPGetAPI: this server never opens a stream from its side.
func MCPGetAPI(c *gin.Context) {
	c.Header("Allow", "POST")
	c.Status(http.StatusMethodNotAllowed)
}

func MCPAPI(c *gin.Context) {
	if origin := c.GetHeader("Origin"); origin != "" {
		if u, err := url.Parse(origin); err != nil || u.Host != strings.Split(c.Request.Host, ",")[0] {
			c.JSON(http.StatusForbidden, gin.H{"error": "origin not allowed"})
			return
		}
	}
	username := utils.GetUserFromContext(c)
	if username == "" || utils.GetAgentFromContext(c) != "api" {
		c.Header("WWW-Authenticate", `Bearer realm="api key"`)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "an API key is required (Authorization: Bearer sk-...)"})
		return
	}

	var req mcpRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Method == "" {
		c.JSON(http.StatusBadRequest, mcpResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &mcpError{-32700, "invalid JSON-RPC request"}})
		return
	}
	if len(req.ID) == 0 || string(req.ID) == "null" {
		c.Status(http.StatusAccepted) // a notification (e.g. notifications/initialized)
		return
	}

	result, rpcErr := mcpHandle(c, username, req)
	resp := mcpResponse{JSONRPC: "2.0", ID: req.ID, Result: result, Error: rpcErr}
	c.JSON(http.StatusOK, resp)
}

func mcpHandle(c *gin.Context, username string, req mcpRequest) (interface{}, *mcpError) {
	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &params)
		version := mcpProtocolVersions[0]
		if utils.Contains(params.ProtocolVersion, mcpProtocolVersions) {
			version = params.ProtocolVersion
		}
		return map[string]interface{}{
			"protocolVersion": version,
			"capabilities":    map[string]interface{}{"tools": map[string]interface{}{"listChanged": false}},
			"serverInfo":      map[string]interface{}{"name": "zmind-video", "version": "1.0.0"},
			"instructions":    "Use generate_video to make short videos, then poll get_video_status until it is completed and share the link.",
		}, nil
	case "ping":
		return map[string]interface{}{}, nil
	case "tools/list":
		return map[string]interface{}{"tools": mcpTools}, nil
	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return nil, &mcpError{-32602, "invalid params"}
		}
		switch params.Name {
		case "generate_video":
			return mcpGenerateVideo(c, username, params.Arguments), nil
		case "get_video_status":
			return mcpVideoStatus(c, username, params.Arguments), nil
		}
		return nil, &mcpError{-32602, "unknown tool " + params.Name}
	}
	return nil, &mcpError{-32601, "method not found: " + req.Method}
}

func mcpGenerateVideo(c *gin.Context, username string, raw json.RawMessage) map[string]interface{} {
	var args struct {
		Prompt      string `json:"prompt"`
		Model       string `json:"model"`
		Seconds     *int   `json:"seconds"`
		Resolution  string `json:"resolution"`
		AspectRatio string `json:"aspect_ratio"`
		ImageURL    string `json:"image_url"`
	}
	if err := json.Unmarshal(raw, &args); err != nil || strings.TrimSpace(args.Prompt) == "" {
		return mcpText("prompt is required", true)
	}
	if args.Model == "" {
		args.Model = mcpDefaultVideoModel
	}
	if err := globals.CheckRetiredModel(args.Model); err != nil {
		return mcpText(err.Error(), true)
	}
	if !globals.IsVideoModel(args.Model) {
		return mcpText(fmt.Sprintf("%s is not a video model", args.Model), true)
	}
	if err := auth.CheckTokenModel(c, args.Model); err != nil {
		return mcpText(err.Error(), true)
	}
	// a sub-key's per-minute limit counts each video started here (19.101:
	// only POST /v1/videos was counted, the MCP tool was not); listing the
	// tools or polling a job is not counted
	if token := auth.GetTokenContext(c); token != nil {
		if ok, retry := auth.CheckTokenRate(utils.GetCacheFromContext(c), token, time.Now()); !ok {
			return mcpText(fmt.Sprintf("这把 API Key 每分钟最多请求 %d 次，请 %d 秒后再试（this api key is limited to %d requests per minute, please retry in %d seconds）",
				token.RateLimit, retry, token.RateLimit, retry), true)
		}
	}

	form := RelayVideoForm{Model: args.Model, Prompt: args.Prompt, Duration: args.Seconds}
	if args.Resolution != "" {
		form.Resolution = &args.Resolution
	}
	if args.AspectRatio != "" {
		form.AspectRatio = &args.AspectRatio
	}
	if img := strings.TrimSpace(args.ImageURL); img != "" {
		if !strings.HasPrefix(img, "https://") && !strings.HasPrefix(img, "data:image/") {
			return mcpText("image_url must be an https URL or a data URL", true)
		}
		form.InputReference = &img
	}

	db := utils.GetDBFromContext(c)
	job, err := startVideoJob(db, utils.GetCacheFromContext(c), &auth.User{Username: username}, auth.GetTokenID(c), form)
	if err != nil {
		return mcpText("could not start the video: "+err.Error(), true)
	}
	return mcpText(fmt.Sprintf("Video job %s started (%s, %d s, %s, %s). Up to %.1f points are held and the actual cost is charged when it is done. "+
		"It usually takes 1-3 minutes: call get_video_status with job_id %q in about 30 seconds.",
		job.ID, job.Model, job.Seconds, job.Resolution, job.Aspect, job.Reserved, job.ID), false)
}

func mcpVideoStatus(c *gin.Context, username string, raw json.RawMessage) map[string]interface{} {
	var args struct {
		JobID string `json:"job_id"`
	}
	if err := json.Unmarshal(raw, &args); err != nil || strings.TrimSpace(args.JobID) == "" {
		return mcpText("job_id is required", true)
	}
	db := utils.GetDBFromContext(c)
	user := &auth.User{Username: username}
	job, err := getVideoJob(db, strings.TrimSpace(args.JobID), user.GetID(db))
	if err != nil {
		return mcpText("no video job with this id for this account", true)
	}
	view := videoJobView(c, job)
	switch job.Status {
	case videoCompleted:
		return mcpText(fmt.Sprintf("The video is ready (%s s, %s, %s): %s\nThe link is valid for 30 days. %.2f points were charged.",
			view.Seconds, job.Resolution, job.Aspect, view.Url, job.Quota), false)
	case videoFailed:
		return mcpText("The video failed: "+job.Error+" (the points held were returned).", true)
	}
	return mcpText(fmt.Sprintf("The video is %s (%d%%). Check again in about 30 seconds.",
		strings.ReplaceAll(job.Status, "_", " "), job.Progress), false)
}
