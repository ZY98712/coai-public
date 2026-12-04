package web

import (
	"chat/globals"
	"chat/manager/conversation"
	"chat/utils"
	"fmt"
	"regexp"
	"strings"
	"time"
)

type Hook func(message []globals.Message, token int) (string, error)

// searchQuery is what is looked up: the words of the latest message,
// without attached files and pictures (a message with a photo used to send
// megabytes of base64 as the query, which always failed), at most 300
// characters.
func searchQuery(text string) string {
	text = fileBlock.ReplaceAllString(text, " ")
	text = dataURL.ReplaceAllString(text, " ")
	text = utils.PlainText(text)
	text = strings.Join(strings.Fields(text), " ")
	if r := []rune(text); len(r) > 300 {
		text = string(r[:300])
	}
	return text
}

var (
	fileBlock = regexp.MustCompile("(?s)```file\\n\\[\\[.*?]]\\n.*?\\n```")
	dataURL   = regexp.MustCompile(`data:[a-zA-Z0-9/+.-]+;base64,[A-Za-z0-9+/=]+`)
)

func toWebSearchingMessage(message []globals.Message) []globals.Message {
	query := searchQuery(message[len(message)-1].Content)
	if query == "" {
		return message
	}
	data, err := GenerateSearchResult(query)
	if err != nil {
		// a failed search is not given to the model as results (it then
		// made up sources): it is told the search did not work
		return utils.Insert(message, 0, globals.Message{
			Role: globals.System,
			Content: fmt.Sprintf("The user turned on web search, but the search failed this time (current time: %s). "+
				"Answer from your own knowledge, say briefly at the start that the web search did not work, and do not invent sources or links.",
				time.Now().Format("2006-01-02 15:04:05")),
		})
	}

	return utils.Insert(message, 0, globals.Message{
		Role: globals.System,
		Content: fmt.Sprintf("You will play the role of an AI Q&A assistant, where your knowledge base is not offline, but can be networked in real time, and you can provide real-time networked information with links to networked search sources."+
			"Current time: %s, Real-time internet search results: %s",
			time.Now().Format("2006-01-02 15:04:05"), data,
		),
	})
}

func ToChatSearched(instance *conversation.Conversation, restart bool) []globals.Message {
	segment := conversation.CopyMessage(instance.GetChatMessage(restart))

	if instance.IsEnableWeb() {
		segment = toWebSearchingMessage(segment)
	}

	return segment
}

func ToSearched(enable bool, message []globals.Message) []globals.Message {
	if enable {
		return toWebSearchingMessage(message)
	}

	return message
}
