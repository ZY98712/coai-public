package ppt

import (
	"chat/auth"
	"chat/globals"
	"chat/manager"
	"chat/utils"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

func fail(c *gin.Context, err error) {
	c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
}

// OutlineAPI asks the chosen model for a presentation outline. The request
// is billed like a chat message with that model.
func OutlineAPI(c *gin.Context) {
	user := auth.RequireAuth(c)
	if user == nil {
		return
	}
	if c.GetString("agent") != "token" {
		fail(c, errors.New("please use the website"))
		return
	}

	var form Request
	if err := c.ShouldBindJSON(&form); err != nil {
		fail(c, errors.New("invalid request"))
		return
	}
	if err := form.Validate(); err != nil {
		fail(c, err)
		return
	}
	if globals.IsOpenAIDalleModel(form.Model) || globals.IsGoogleImagenModel(form.Model) || globals.IsVideoModel(form.Model) {
		fail(c, errors.New("please choose a chat model"))
		return
	}

	reply, quota := manager.NativeChatHandler(c, user, form.Model, []globals.Message{
		{Role: globals.User, Content: form.Prompt()},
	}, false)

	outline, err := ParseOutline(reply)
	if err != nil {
		// NativeChatHandler returns errors (no balance, upstream failure) as
		// the reply text with no charge; show those as they are.
		if quota == 0 && strings.TrimSpace(reply) != "" && !strings.Contains(reply, "{") {
			fail(c, errors.New(utils.Extract(reply, 300, "...")))
			return
		}
		globals.Info(fmt.Sprintf("[ppt] unreadable outline from %s: %s", form.Model, utils.Extract(reply, 200, "...")))
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error() + ", please try again or choose another model", "quota": quota})
		return
	}

	c.JSON(http.StatusOK, gin.H{"status": true, "data": outline, "quota": quota})
}
