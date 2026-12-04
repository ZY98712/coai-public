package manager

import (
	"chat/auth"
	"chat/memory"
	"database/sql"

	"github.com/gin-gonic/gin"
)

// webMemoryPrompt handles a remember/forget command in the latest user
// message of a website chat and returns the user's memory prompt ("" when
// memory is off for the user or the model).
func webMemoryPrompt(db *sql.DB, user *auth.User, model, latestUserText string) string {
	if user == nil || !memory.ModelEligible(model) {
		return ""
	}
	userID := user.GetID(db)
	scope, ok := memory.ResolveScope(db, userID, memory.SourceWeb, 0, 0)
	if !ok {
		return ""
	}
	return memory.Apply(db, userID, scope, latestUserText)
}

// apiMemoryPrompt does the same for an API request: the main key uses the
// account memory when the user allows it, a sub-key follows its own memory
// setting (off by default).
func apiMemoryPrompt(c *gin.Context, db *sql.DB, user *auth.User, model, latestUserText string) string {
	if user == nil || !memory.ModelEligible(model) {
		return ""
	}
	src, tokenID, mode := memory.SourceMainKey, int64(0), 0
	if t := auth.GetTokenContext(c); t != nil {
		src, tokenID, mode = memory.SourceSubKey, t.Id, t.MemoryMode
	}
	userID := user.GetID(db)
	scope, ok := memory.ResolveScope(db, userID, src, tokenID, mode)
	if !ok {
		return ""
	}
	return memory.Apply(db, userID, scope, latestUserText)
}
