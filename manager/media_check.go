package manager

import (
	"chat/auth"
	"chat/globals"
	"chat/utils"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// Picture and video prompts go through the same checks as chat messages
// (19.98): the jailbreak check and the content check, before anything is
// sent to the provider (OpenAI, xAI). They used to go straight through, so a
// refused prompt counted against the site's provider accounts.

// blockedError: a request the checks stopped (not sent, not charged).
type blockedError struct {
	message   string
	jailbreak bool
}

func (e *blockedError) Error() string { return e.message }

// status is the HTTP status and error type for the client: 403 for a
// jailbreak (like the chat APIs), 400 for the content check.
func (e *blockedError) status() (int, string) {
	if e.jailbreak {
		return http.StatusForbidden, "permission_error"
	}
	return http.StatusBadRequest, "invalid_request_error"
}

// mediaBlocked checks a picture or video prompt and an input picture (a
// data URL or a link; "" for none).
func mediaBlocked(db *sql.DB, user *auth.User, model, prompt, image string) *blockedError {
	if message, blocked := jailbreakBlocked(db, user, model, []string{prompt}); blocked {
		return &blockedError{message: message, jailbreak: true}
	}
	typed := utils.PlainText(prompt)
	if typed == "" && image == "" {
		return nil
	}
	if verdict := checkContent(typed, image); verdict.Blocked {
		userID := int64(0)
		if user != nil {
			userID = user.GetID(db)
		}
		recordBlocked(db, userID, "api", model, typed, verdict)
		return &blockedError{message: verdict.Reason()}
	}
	return nil
}

// sendBlocked answers a request the checks stopped.
func sendBlocked(c interface {
	JSON(int, interface{})
}, err *blockedError) {
	status, kind := err.status()
	c.JSON(status, RelayErrorResponse{Error: TranshipmentError{Message: err.message, Type: kind}})
}

// asBlocked finds a blockedError in err.
func asBlocked(err error) (*blockedError, bool) {
	var b *blockedError
	ok := errors.As(err, &b)
	return b, ok
}

// apiContentBlocked runs the content check on an API request: its newest
// user message with that message's first picture (19.98: pictures were not
// checked on the API, only on the website) and its system prompt (19.98).
// A refusal is recorded; the message for the client is returned.
func apiContentBlocked(db *sql.DB, user *auth.User, model, latest, image, system string) (string, bool) {
	for _, part := range []struct{ text, image string }{{latest, image}, {system, ""}} {
		typed := utils.PlainText(part.text)
		if typed == "" && part.image == "" {
			continue
		}
		if verdict := checkContent(typed, part.image); verdict.Blocked {
			userID := int64(0)
			if user != nil {
				userID = user.GetID(db)
			}
			recordBlocked(db, userID, "api", model, typed, verdict)
			return verdict.Reason(), true
		}
	}
	return "", false
}

// latestAnthropicImage is the first picture of the newest user message of
// a /v1/messages body, as a data URL or a link ("" when none).
func latestAnthropicImage(body []byte) string {
	var req struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if json.Unmarshal(body, &req) != nil {
		return ""
	}
	for i := len(req.Messages) - 1; i >= 0; i-- {
		if req.Messages[i].Role != "user" {
			continue
		}
		var blocks []struct {
			Type   string `json:"type"`
			Source struct {
				Type      string `json:"type"`
				MediaType string `json:"media_type"`
				Data      string `json:"data"`
				URL       string `json:"url"`
			} `json:"source"`
		}
		if json.Unmarshal(req.Messages[i].Content, &blocks) != nil {
			return ""
		}
		for _, b := range blocks {
			if b.Type != "image" {
				continue
			}
			switch b.Source.Type {
			case "base64":
				if b.Source.Data != "" && strings.HasPrefix(b.Source.MediaType, "image/") {
					return "data:" + b.Source.MediaType + ";base64," + b.Source.Data
				}
			case "url":
				return b.Source.URL
			}
		}
		return ""
	}
	return ""
}

// latestResponsesImage is the first picture of the newest user message of
// a /v1/responses body ("" when none).
func latestResponsesImage(body []byte) string {
	var req struct {
		Input json.RawMessage `json:"input"`
	}
	if json.Unmarshal(body, &req) != nil {
		return ""
	}
	var items []struct {
		Type    string          `json:"type"`
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(req.Input, &items) != nil {
		return ""
	}
	for i := len(items) - 1; i >= 0; i-- {
		if (items[i].Type != "" && items[i].Type != "message") || items[i].Role != "user" {
			continue
		}
		var blocks []struct {
			Type     string `json:"type"`
			ImageURL string `json:"image_url"`
		}
		if json.Unmarshal(items[i].Content, &blocks) != nil {
			return ""
		}
		for _, b := range blocks {
			if b.Type == "input_image" && b.ImageURL != "" {
				return b.ImageURL
			}
		}
		return ""
	}
	return ""
}

// anthropicSystemText and responsesInstructions: the system prompt of a
// request, for the content check.
func anthropicSystemText(body []byte) string {
	var req struct {
		System json.RawMessage `json:"system"`
	}
	if json.Unmarshal(body, &req) != nil {
		return ""
	}
	return promptText(req.System)
}

func responsesInstructions(body []byte) string {
	var req struct {
		Instructions string `json:"instructions"`
	}
	_ = json.Unmarshal(body, &req)
	return req.Instructions
}

// chatSystemText: the system messages of a /v1/chat/completions request.
func chatSystemText(messages []globals.Message) string {
	var b strings.Builder
	for _, m := range messages {
		if m.Role == globals.System {
			b.WriteString(m.Content)
			b.WriteString("\n")
		}
	}
	return b.String()
}
