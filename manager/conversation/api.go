package conversation

import (
	"chat/auth"
	"chat/utils"
	"compress/gzip"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

// writeJSON sends a JSON answer, gzip-compressed when the browser accepts
// it and the answer is not tiny.
func writeJSON(c *gin.Context, value interface{}) {
	data, err := json.Marshal(value)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": false, "message": err.Error()})
		return
	}
	header := c.Writer.Header()
	header.Set("Content-Type", "application/json; charset=utf-8")
	header.Add("Vary", "Accept-Encoding")
	if len(data) < 2048 || !strings.Contains(c.GetHeader("Accept-Encoding"), "gzip") {
		c.Status(http.StatusOK)
		_, _ = c.Writer.Write(data)
		return
	}
	header.Set("Content-Encoding", "gzip")
	header.Del("Content-Length")
	c.Status(http.StatusOK)
	zw, _ := gzip.NewWriterLevel(c.Writer, gzip.BestSpeed)
	_, _ = zw.Write(data)
	_ = zw.Close()
}

type ShareForm struct {
	Id   int64 `json:"id"`
	Refs []int `json:"refs"`
}

type RenameConversationForm struct {
	Id   int64  `json:"id"`
	Name string `json:"name"`
}

type DeleteMaskForm struct {
	Id int `json:"id" binding:"required"`
}

type LoadMaskResponse struct {
	Status bool   `json:"status"`
	Data   []Mask `json:"data"`
	Error  string `json:"error"`
}

type CommonMaskResponse struct {
	Status bool   `json:"status"`
	Error  string `json:"error"`
}

func ListAPI(c *gin.Context) {
	user := auth.GetUser(c)
	if user == nil {
		c.JSON(http.StatusOK, gin.H{
			"status":  false,
			"message": "user not found",
		})
		return
	}

	db := utils.GetDBFromContext(c)
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", strconv.Itoa(ConversationPageSize)))
	if limit <= 0 || limit > 500 {
		limit = ConversationPageSize
	}
	// one more than asked tells whether there are older ones
	conversations := LoadConversationList(db, user.GetID(db), offset, limit+1, c.Query("q"))
	more := len(conversations) > limit
	if more {
		conversations = conversations[:limit]
	}
	c.JSON(http.StatusOK, gin.H{
		"status":  true,
		"message": "",
		"data":    conversations,
		"more":    more,
	})
}

func LoadAPI(c *gin.Context) {
	user := auth.GetUser(c)
	if user == nil {
		c.JSON(http.StatusOK, gin.H{
			"status":  false,
			"message": "user not found",
		})
		return
	}

	db := utils.GetDBFromContext(c)
	id, err := strconv.ParseInt(c.Query("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"status":  false,
			"message": "invalid id",
		})
		return
	}
	conversation := LoadConversation(db, user.GetID(db), id)
	if conversation == nil {
		c.JSON(http.StatusOK, gin.H{
			"status":  false,
			"message": "conversation not found",
		})
		return
	}
	// big pictures are sent as links (see media.go), and the answer is
	// compressed: a long conversation is mostly text
	light := *conversation
	light.Message = lightMessages(user.GetID(db), id, conversation.Message)
	writeJSON(c, gin.H{
		"status":  true,
		"message": "",
		"data":    light,
	})
}

func DeleteAPI(c *gin.Context) {
	user := auth.GetUser(c)
	if user == nil {
		c.JSON(http.StatusOK, gin.H{
			"status":  false,
			"message": "user not found",
		})
		return
	}

	db := utils.GetDBFromContext(c)
	id, err := strconv.ParseInt(c.Query("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"status":  false,
			"message": "invalid id",
		})
		return
	}
	conversation := LoadConversation(db, user.GetID(db), id)
	if conversation == nil {
		c.JSON(http.StatusOK, gin.H{
			"status":  false,
			"message": "conversation not found",
		})
		return
	}
	conversation.DeleteConversation(db)
	c.JSON(http.StatusOK, gin.H{
		"status":  true,
		"message": "",
	})
}

func RenameAPI(c *gin.Context) {
	user := auth.GetUser(c)
	if user == nil {
		c.JSON(http.StatusOK, gin.H{
			"status":  false,
			"message": "user not found",
		})
		return
	}

	db := utils.GetDBFromContext(c)
	var form RenameConversationForm
	if err := c.ShouldBindJSON(&form); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"status":  false,
			"message": "invalid form",
		})
		return
	}

	conversation := LoadConversation(db, user.GetID(db), form.Id)
	if conversation == nil {
		c.JSON(http.StatusOK, gin.H{
			"status":  false,
			"message": "conversation not found",
		})
		return
	}
	conversation.RenameConversation(db, form.Name)
	c.JSON(http.StatusOK, gin.H{
		"status":  true,
		"message": "",
	})
}

func CleanAPI(c *gin.Context) {
	user := auth.GetUser(c)
	if user == nil {
		c.JSON(http.StatusOK, gin.H{
			"status":  false,
			"message": "user not found",
		})
		return
	}

	db := utils.GetDBFromContext(c)
	if err := DeleteAllConversations(db, *user); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"status":  false,
			"message": err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status":  true,
		"message": "",
	})
}

func ShareAPI(c *gin.Context) {
	user := auth.GetUser(c)
	if user == nil {
		c.JSON(http.StatusOK, gin.H{
			"status":  false,
			"message": "user not found",
		})
		return
	}

	db := utils.GetDBFromContext(c)
	var form ShareForm
	if err := c.ShouldBindJSON(&form); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"status":  false,
			"message": "invalid form",
		})
		return
	}

	if hash, err := ShareConversation(db, user, form.Id, form.Refs); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"status":  false,
			"message": err.Error(),
		})
		return
	} else {
		c.JSON(http.StatusOK, gin.H{
			"status":  true,
			"message": "",
			"data":    hash,
		})
	}
}

func ViewAPI(c *gin.Context) {
	db := utils.GetDBFromContext(c)
	hash := strings.TrimSpace(c.Query("hash"))
	if hash == "" {
		c.JSON(http.StatusOK, gin.H{
			"status":  false,
			"message": "invalid hash",
		})
		return
	}

	shared, err := GetSharedConversation(db, hash)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"status":  false,
			"message": err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status":  true,
		"message": "",
		"data":    shared,
	})
}

func ListSharingAPI(c *gin.Context) {
	user := auth.GetUser(c)
	if user == nil {
		c.JSON(http.StatusOK, gin.H{
			"status":  false,
			"message": "user not found",
		})
		return
	}

	db := utils.GetDBFromContext(c)
	data := ListSharedConversation(db, user)
	c.JSON(http.StatusOK, gin.H{
		"status":  true,
		"message": "",
		"data":    data,
	})
}

func DeleteSharingAPI(c *gin.Context) {
	user := auth.GetUser(c)
	if user == nil {
		c.JSON(http.StatusOK, gin.H{
			"status":  false,
			"message": "user not found",
		})
		return
	}

	db := utils.GetDBFromContext(c)
	hash := strings.TrimSpace(c.Query("hash"))
	if hash == "" {
		c.JSON(http.StatusOK, gin.H{
			"status":  false,
			"message": "invalid hash",
		})
		return
	}

	if err := DeleteSharedConversation(db, user, hash); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"status":  false,
			"message": err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status":  true,
		"message": "",
	})
}

func LoadMaskAPI(c *gin.Context) {
	db := utils.GetDBFromContext(c)
	username := utils.GetUserFromContext(c)

	if username == "" {
		c.JSON(http.StatusOK, LoadMaskResponse{
			Status: false,
			Error:  "authentication_error",
		})
		return
	}

	user := &auth.User{
		Username: username,
	}

	masks, err := LoadMask(db, user)
	if err != nil {
		c.JSON(http.StatusOK, LoadMaskResponse{
			Status: false,
			Error:  err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, LoadMaskResponse{
		Status: true,
		Data:   masks,
	})
}

func DeleteMaskAPI(c *gin.Context) {
	db := utils.GetDBFromContext(c)
	username := utils.GetUserFromContext(c)

	if username == "" {
		c.JSON(http.StatusOK, CommonMaskResponse{
			Status: false,
			Error:  "authentication_error",
		})
		return
	}

	user := &auth.User{
		Username: username,
	}

	var form DeleteMaskForm
	if err := c.ShouldBindJSON(&form); err != nil {
		c.JSON(http.StatusOK, CommonMaskResponse{
			Status: false,
			Error:  "invalid_request_error",
		})
		return
	}

	mask := Mask{
		Id: form.Id,
	}

	err := mask.Delete(db, user)
	if err != nil {
		c.JSON(http.StatusOK, CommonMaskResponse{
			Status: false,
			Error:  err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, CommonMaskResponse{
		Status: true,
	})
}

func SaveMaskAPI(c *gin.Context) {
	db := utils.GetDBFromContext(c)
	username := utils.GetUserFromContext(c)

	if username == "" {
		c.JSON(http.StatusOK, CommonMaskResponse{
			Status: false,
			Error:  "authentication_error",
		})
		return
	}

	user := &auth.User{
		Username: username,
	}

	var mask Mask
	if err := c.ShouldBindJSON(&mask); err != nil {
		c.JSON(http.StatusOK, CommonMaskResponse{
			Status: false,
			Error:  "invalid_request_error",
		})
		return
	}

	err := mask.Save(db, user)
	if err != nil {
		c.JSON(http.StatusOK, CommonMaskResponse{
			Status: false,
			Error:  err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, CommonMaskResponse{
		Status: true,
	})
}

// PinAPI pins or unpins a conversation: POST /conversation/pin
// {"id": 3, "pinned": true} (19.80).
func PinAPI(c *gin.Context) {
	user := auth.GetUser(c)
	if user == nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "message": "user not found"})
		return
	}
	var form struct {
		Id     int64 `json:"id"`
		Pinned bool  `json:"pinned"`
	}
	if err := c.ShouldBindJSON(&form); err != nil || form.Id <= 0 {
		c.JSON(http.StatusOK, gin.H{"status": false, "message": "invalid conversation id"})
		return
	}
	db := utils.GetDBFromContext(c)
	if err := PinConversation(db, user.GetID(db), form.Id, form.Pinned); err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true})
}
