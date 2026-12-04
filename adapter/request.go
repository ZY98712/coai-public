package adapter

import (
	adaptercommon "chat/adapter/common"
	"chat/globals"
	"chat/utils"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// isInterrupted: the website user stopped the answer ("signal" from the stop
// button, "interrupted" from the hook that aborts the upstream). It must
// not be retried or sent to another channel: each new attempt sends the
// whole prompt again (paid by the site) only to be aborted again.
const interruptedMessage = "interrupted"

func isInterrupted(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	// exact matches only: an upstream message that merely contains the word
	// "signal" is a real error (19.67)
	return msg == "signal" || msg == interruptedMessage
}

func IsAvailableError(err error) bool {
	return err != nil && !isInterrupted(err)
}

func IsSkipError(err error) bool {
	var partial *partialResponseError
	var started *videoStartedError
	return err == nil || errors.As(err, &partial) || errors.As(err, &started) || isInterrupted(err)
}

// videoStartedError: a video failed after the provider had started making
// it (timed out, could not be saved, blocked). It is not made again on this
// or another channel — the provider may charge each attempt — the user
// decides whether to try again (19.66).
type videoStartedError struct{ error }

func (e *videoStartedError) Unwrap() error { return e.error }

// IsVideoStartedError: see videoStartedError.
func IsVideoStartedError(err error) bool {
	var started *videoStartedError
	return errors.As(err, &started)
}

// IsPartialError: the request failed after part of the answer was sent to
// the user (network cut, upstream error, timeout). The part sent is billed.
func IsPartialError(err error) bool {
	var partial *partialResponseError
	return errors.As(err, &partial)
}

// Once content is delivered, retrying would concatenate separate completions
// but bill only the last attempt's usage. Preserve the existing no-charge-on-
// error policy and stop retries/failover instead.
type partialResponseError struct{ error }

func (e *partialResponseError) Unwrap() error { return e.error }

// maxQPSRetries caps the waits for a provider's rate limit (it used to
// retry forever when nothing cancelled the request): 19.67
const maxQPSRetries = 10

func isQPSOverLimit(model string, err error) bool {
	if strings.Contains(model, "spark-desk") {
		return strings.Contains(err.Error(), "AppIdQpsOverFlowError")
	}
	return false
}

func NewChatRequest(conf globals.ChannelConfig, props *adaptercommon.ChatProps, hook globals.Hook) error {
	emitted := false
	err := createChatRequest(conf, props, func(chunk *globals.Chunk) error {
		if chunk != nil && !chunk.IsEmpty() {
			emitted = true
		}
		return hook(chunk)
	})
	if err != nil && props.Ctx != nil && props.Ctx.Err() != nil {
		// stopped on purpose (stop button, client gone): not a failure, no
		// retry and no other channel
		err = errors.New(interruptedMessage)
	}
	if err != nil && emitted {
		// shown to the user and kept in the conversation: no channel
		// address or key in it (19.67)
		return &partialResponseError{conf.ProcessError(err)}
	}

	retries := conf.GetRetry()
	props.Current++

	if IsAvailableError(err) {
		if isQPSOverLimit(props.OriginalModel, err) && props.Current < maxQPSRetries {
			// sleep for 0.5s to avoid qps limit

			globals.Info(fmt.Sprintf("qps limit for %s, sleep and retry (times: %d)", props.OriginalModel, props.Current))
			time.Sleep(500 * time.Millisecond)
			return NewChatRequest(conf, props, hook)
		}

		if props.Current < retries {
			content := strings.Replace(err.Error(), "\n", "", -1)
			globals.Warn(fmt.Sprintf("retrying chat request for %s (attempt %d/%d, error: %s)", props.OriginalModel, props.Current+1, retries, content))
			return NewChatRequest(conf, props, hook)
		}
	}

	return conf.ProcessError(err)
}

func NewVideoRequest(conf globals.ChannelConfig, props *adaptercommon.VideoProps, hook globals.Hook) error {
	started := false
	onStarted := props.OnStarted
	props.OnStarted = func(id string) error {
		started = true
		if onStarted != nil {
			return onStarted(id)
		}
		return nil
	}
	err := createVideoRequest(conf, props, hook)
	props.OnStarted = onStarted
	if err != nil && started && !isInterrupted(err) {
		return &videoStartedError{conf.ProcessError(err)}
	}

	retries := conf.GetRetry()
	props.Current++

	if IsAvailableError(err) {
		if isQPSOverLimit(props.OriginalModel, err) && props.Current < maxQPSRetries {
			// sleep for 0.5s to avoid qps limit

			globals.Info(fmt.Sprintf("qps limit for %s, sleep and retry (times: %d)", props.OriginalModel, props.Current))
			time.Sleep(500 * time.Millisecond)
			return NewVideoRequest(conf, props, hook)
		}

		if props.Current < retries {
			content := strings.Replace(err.Error(), "\n", "", -1)
			globals.Info(fmt.Sprintf("retrying error request for %s (attempt %d/%d, error: %s)", props.OriginalModel, props.Current+1, retries, content))
			return NewVideoRequest(conf, props, hook)
		}
	}

	return conf.ProcessError(err)
}

// Images generated earlier in a conversation that are shown again to a model
// that can see images: vision chat models get the latest two, GPT image
// models the latest one (the image to edit).
const (
	maxCarriedImagesVision = 2
	maxCarriedImagesEdit   = 1

	// Larger inline images are not carried (they keep only the "[image]"
	// marker): Claude rejects images over 5 MB, and one oversized image
	// would fail the whole request.
	maxCarriedImageChars = 5_000_000
)

// ClearMessages prepares chat history before it is sent upstream.
//   - Assistant messages: images generated earlier in the conversation are
//     stored inline as base64. Sending them back as text would cost hundreds
//     of thousands of tokens per message (and can overflow the context), so
//     they are replaced with a short "[image]" marker for every model.
//   - Models that can see images (vision chat models and GPT image models)
//     get the most recent generated images back as real images: chat APIs
//     only accept images from the user, so each one is attached to the user
//     message that follows it, after globals.CarriedImageNote.
//   - User messages: vision and GPT image models keep uploaded images; for
//     other models the base64 data is truncated as before.
func ClearMessages(model string, messages []globals.Message) []globals.Message {
	vision := globals.IsVisionModel(model)
	// Image edit and video models take the latest image as their input
	// (the picture to edit, or to animate).
	edit := globals.IsImageEditModel(model) || globals.IsVideoModel(model)

	limit := 0
	switch {
	case vision:
		limit = maxCarriedImagesVision
	case edit:
		limit = maxCarriedImagesEdit
	}
	// Image edit models only read the latest message, so their image goes
	// there even when other messages came in between.
	carried := carryGeneratedImages(messages, limit, edit && !vision)

	result := make([]globals.Message, 0, len(messages))
	for i, message := range messages {
		switch message.Role {
		case globals.Assistant:
			message.Content = utils.ReplaceInlineImageMarkdown(message.Content, "[image]")
		case globals.User:
			if !vision && !edit {
				images := utils.ExtractBase64Images(message.Content)
				for _, image := range images {
					if len(image) <= 46 {
						continue
					}

					message.Content = strings.Replace(message.Content, image, utils.Extract(image, 46, " ..."), -1)
				}
			}
			for _, image := range carried[i] {
				message.Content += "\n\n" + globals.CarriedImageNote + "\n" + image
			}
		}
		result = append(result, message)
	}
	return result
}

var markdownImageUrl = regexp.MustCompile(`!\[([^\]]*)\]\((https?://[^)\s]+)\)`)

// generatedImageUrls returns the image urls in markdown, skipping videos
// (rendered as ![video](url)), which are not images a model can read.
func generatedImageUrls(content string) []string {
	var urls []string
	for _, m := range markdownImageUrl.FindAllStringSubmatch(content, -1) {
		if m[1] != "video" {
			urls = append(urls, m[2])
		}
	}
	return urls
}

// carryGeneratedImages picks the latest limit images generated in assistant
// messages and maps the index of the user message that follows each one (or,
// with toLatest, the last user message) to the images to attach there,
// oldest first. Images with no later user message are not carried.
func carryGeneratedImages(messages []globals.Message, limit int, toLatest bool) map[int][]string {
	carried := map[int][]string{}
	if limit <= 0 {
		return carried
	}

	nextUser, lastUser := -1, -1
	count := 0
	for i := len(messages) - 1; i >= 0 && count < limit; i-- {
		switch messages[i].Role {
		case globals.User:
			nextUser = i
			if lastUser < 0 {
				lastUser = i
			}
		case globals.Assistant:
			if nextUser < 0 {
				continue
			}
			target := nextUser
			if toLatest {
				target = lastUser
			}
			images := append(utils.ExtractBase64FromMarkdown(messages[i].Content),
				generatedImageUrls(messages[i].Content)...)
			for j := len(images) - 1; j >= 0 && count < limit; j-- {
				if len(images[j]) > maxCarriedImageChars {
					continue
				}
				carried[target] = append([]string{images[j]}, carried[target]...)
				count++
			}
		}
	}
	return carried
}
