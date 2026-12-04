package manager

import (
	"chat/admin"
	"chat/channel"
	"chat/globals"
	"github.com/gin-gonic/gin"
	"net/http"
	"strings"
	"time"
)

func ModelAPI(c *gin.Context) {
	c.JSON(http.StatusOK, withoutRetired(globals.V1ListModels))
}

// withoutRetired drops models OpenAI has shut down from /v1/models.
func withoutRetired(list globals.ListModels) globals.ListModels {
	data := make([]globals.ListModelsItem, 0, len(list.Data))
	for _, item := range list.Data {
		if !globals.IsRetiredModel(item.Id) {
			data = append(data, item)
		}
	}
	return globals.ListModels{Object: list.Object, Data: data}
}

func MarketAPI(c *gin.Context) {
	c.JSON(http.StatusOK, marketWithVision(admin.MarketInstance.GetModels()))
}

// marketWithVision marks the models the backend sends images to (vision chat
// models and GPT image models, which edit uploaded images) as vision models,
// so the web app attaches uploaded images directly even if the admin has not
// switched the flag on in the model market.
func marketWithVision(models admin.MarketModelList) admin.MarketModelList {
	now := time.Now()
	result := make(admin.MarketModelList, 0, len(models))
	hasDefault := false
	defaultTo := "" // replacement of a default model that was retired
	for _, model := range models {
		if _, replacement, retired := globals.RetiredModel(model.Id, now); retired {
			// shut down by the vendor or delisted by the site; a default
			// model passes the flag to its replacement
			if model.Default && defaultTo == "" {
				defaultTo = replacement
			}
			continue
		}
		hasDefault = hasDefault || model.Default
		if globals.IsVisionModel(model.Id) || globals.IsImageEditModel(model.Id) || globals.IsVideoModel(model.Id) {
			model.VisionModel = true
		}
		result = append(result, model)
	}
	if !hasDefault && defaultTo != "" {
		for i := range result {
			if result[i].Id == defaultTo {
				result[i].Default = true
				break
			}
		}
	}
	return result
}

func ChargeAPI(c *gin.Context) {
	c.JSON(http.StatusOK, channel.ChargeInstance.ListRules())
}

func PlanAPI(c *gin.Context) {
	c.JSON(http.StatusOK, channel.PlanInstance.GetPlans())
}

// relayErrorStatus maps an error type to the HTTP status OpenAI-style
// clients expect. Client mistakes get 4xx so clients do not retry them;
// running out of points is 403, as on /v1/messages and /v1/responses.
func relayErrorStatus(errType string, err error) int {
	if err != nil {
		msg := err.Error()
		if strings.Contains(msg, "cannot find channel for model") || strings.Contains(msg, "cannot find video job") ||
			(strings.HasPrefix(msg, "model ") && (strings.Contains(msg, " was retired by ") ||
				strings.Contains(msg, " is no longer offered on this site"))) {
			return http.StatusNotFound
		}
	}
	if err != nil && strings.Contains(err.Error(), "rejected by the safety system") {
		return http.StatusBadRequest // the prompt was refused, nothing was charged
	}
	switch errType {
	case "invalid_request_error":
		return http.StatusBadRequest
	case "authentication_error":
		return http.StatusUnauthorized
	case "permission_error", "access_denied_error", "quota_exceeded_error":
		return http.StatusForbidden
	}
	return http.StatusBadGateway // the upstream model failed
}

func sendErrorResponse(c *gin.Context, err error, types ...string) {
	var errType string
	if len(types) > 0 {
		errType = types[0]
	} else {
		errType = "chatnio_api_error"
	}

	c.JSON(relayErrorStatus(errType, err), RelayErrorResponse{
		Error: TranshipmentError{
			Message: err.Error(),
			Type:    errType,
		},
	})
}

func abortWithErrorResponse(c *gin.Context, err error, types ...string) {
	sendErrorResponse(c, err, types...)
	c.Abort()
}
