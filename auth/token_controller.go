package auth

import (
	"chat/utils"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

// Key management is only allowed from a logged-in website session. A request
// authenticated with an API key (main key or sub-key) cannot list, create,
// change or delete keys.
func getTokenManager(c *gin.Context) *User {
	user := GetUser(c)
	if user == nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": "user not found"})
		return nil
	}
	if c.GetString("agent") != "token" {
		c.JSON(http.StatusForbidden, gin.H{"status": false, "error": "api keys can only be managed from the website"})
		return nil
	}
	return user
}

func ListTokenAPI(c *gin.Context) {
	user := getTokenManager(c)
	if user == nil {
		return
	}

	tokens, err := user.ListTokens(utils.GetDBFromContext(c))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "data": tokens})
}

func UpdateTokenAPI(c *gin.Context) {
	user := getTokenManager(c)
	if user == nil {
		return
	}

	var form ApiToken
	if err := c.ShouldBindJSON(&form); err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}

	db := utils.GetDBFromContext(c)
	var token *ApiToken
	var err error
	if form.Id <= 0 && !CanUseAPI(db, user) {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": ErrAPILocked.Error()})
		return
	}
	if form.Id <= 0 {
		token, err = user.CreateToken(db, form)
	} else {
		token, err = user.UpdateToken(db, form)
	}
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "data": token})
}

func DeleteTokenAPI(c *gin.Context) {
	user := getTokenManager(c)
	if user == nil {
		return
	}

	id, err := strconv.ParseInt(c.Query("id"), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": "invalid id"})
		return
	}
	if err := user.DeleteToken(utils.GetDBFromContext(c), id); err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true})
}
