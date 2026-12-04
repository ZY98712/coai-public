package manager

import (
	"chat/globals"
	"chat/utils"
	"strconv"
	"strings"
)

// videoPrompt splits a user message for a video model into the text prompt
// and an optional image to animate (image-to-video): the last image in the
// message, uploaded or carried from earlier in the conversation.
func videoPrompt(content string) (string, *string) {
	text, images := utils.ExtractImages(content, true)
	text = strings.TrimSpace(strings.ReplaceAll(text, globals.CarriedImageNote, ""))
	if len(images) == 0 {
		return text, nil
	}
	image := images[len(images)-1]
	return text, &image
}

func videoSecondsString(seconds *int) *string {
	s := strconv.Itoa(utils.VideoSeconds(seconds))
	return &s
}

func optionalString(value string) *string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	return &value
}
