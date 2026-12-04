package openai

import (
	adaptercommon "chat/adapter/common"
	"chat/globals"
	"chat/utils"
	"errors"
	"fmt"
)

func hasFiles(messages []globals.Message) bool {
	for _, m := range messages {
		if len(m.Files) > 0 {
			return true
		}
	}
	return false
}

// fileParts are attached PDFs as OpenAI file content parts.
func fileParts(files []globals.FileContent) []MessageContent {
	parts := make([]MessageContent, 0, len(files))
	for _, f := range files {
		parts = append(parts, MessageContent{
			Type: "file",
			File: &FilePart{Filename: f.Filename, FileData: "data:" + f.MediaType + ";base64," + f.Data},
		})
	}
	return parts
}

func formatMessages(props *adaptercommon.ChatProps) interface{} {
	vision := globals.IsVisionModel(props.Model)
	if vision || hasFiles(props.Message) {
		return utils.Each[globals.Message, Message](props.Message, func(message globals.Message) Message {
			if message.Role == globals.User && !vision {
				// a model without vision still gets the attached documents
				text := message.Content
				return Message{
					Role:    message.Role,
					Content: append(fileParts(message.Files), MessageContent{Type: "text", Text: &text}),
					Name:    message.Name,
				}
			}
			if message.Role == globals.User {
				content, urls := utils.ExtractImages(message.Content, true)
				images := utils.EachNotNil[string, MessageContent](urls, func(url string) *MessageContent {
					obj, err := utils.NewImage(url)
					props.Buffer.AddImage(obj)
					if err != nil {
						globals.Info(fmt.Sprintf("cannot process image: %s (source: %s)", err.Error(), utils.Extract(url, 24, "...")))
					}

					return &MessageContent{
						Type: "image_url",
						ImageUrl: &ImageUrl{
							Url: url,
						},
					}
				})

				return Message{
					Role: message.Role,
					Content: append(fileParts(message.Files), utils.Prepend(images, MessageContent{
						Type: "text",
						Text: &content,
					})...),
					Name:         message.Name,
					FunctionCall: message.FunctionCall,
					ToolCalls:    message.ToolCalls,
					ToolCallId:   message.ToolCallId,
				}
			}

			return Message{
				Role: message.Role,
				Content: MessageContents{
					MessageContent{
						Type: "text",
						Text: &message.Content,
					},
				},
				Name:         message.Name,
				FunctionCall: message.FunctionCall,
				ToolCalls:    message.ToolCalls,
				ToolCallId:   message.ToolCallId,
			}
		})
	}

	return props.Message
}

func processChatResponse(data string) *ChatStreamResponse {
	return utils.UnmarshalForm[ChatStreamResponse](data)
}

func processCompletionResponse(data string) *CompletionResponse {
	return utils.UnmarshalForm[CompletionResponse](data)
}

func processChatErrorResponse(data string) *ChatStreamErrorResponse {
	return utils.UnmarshalForm[ChatStreamErrorResponse](data)
}

func getChoices(form *ChatStreamResponse) *globals.Chunk {
	if len(form.Choices) == 0 {
		return &globals.Chunk{Usage: form.Usage.normalized(), ResponseID: form.ID, ResponseModel: form.Model}
	}

	choice := form.Choices[0].Delta

	return &globals.Chunk{
		Usage:         form.Usage.normalized(),
		Content:       choice.Content,
		ToolCall:      choice.ToolCalls,
		FunctionCall:  choice.FunctionCall,
		Finish:        form.Choices[0].FinishReason,
		ResponseID:    form.ID,
		ResponseModel: form.Model,
	}
}

func getCompletionChoices(form *CompletionResponse) string {
	if len(form.Choices) == 0 {
		return ""
	}

	return form.Choices[0].Text
}

func (c *ChatInstance) ProcessLine(data string, isCompletionType bool) (*globals.Chunk, error) {
	if form := processChatErrorResponse(data); form != nil && form.Error.Message != "" {
		return nil, fmt.Errorf("openai error: %s (type: %s)", form.Error.Message, form.Error.Type)
	}
	if isCompletionType {
		// openai legacy support
		if completion := processCompletionResponse(data); completion != nil {
			return &globals.Chunk{
				Usage:   completion.Usage.normalized(),
				Content: getCompletionChoices(completion),
			}, nil
		}

		globals.Warn(fmt.Sprintf("openai error: cannot parse completion response: %s", data))
		return &globals.Chunk{Content: ""}, errors.New("parser error: cannot parse completion response")
	}

	if form := processChatResponse(data); form != nil {
		return getChoices(form), nil
	}

	if form := processChatErrorResponse(data); form != nil {
		return &globals.Chunk{Content: ""}, errors.New(fmt.Sprintf("openai error: %s (type: %s)", form.Error.Message, form.Error.Type))
	}

	globals.Warn(fmt.Sprintf("openai error: cannot parse chat completion response: %s", data))
	return &globals.Chunk{Content: ""}, errors.New("parser error: cannot parse chat completion response")
}
