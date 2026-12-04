package openai

import (
	"bytes"
	adaptercommon "chat/adapter/common"
	"chat/globals"
	"chat/utils"
	"encoding/base64"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
)

type ImageProps struct {
	Model   string
	Prompt  string
	Size    ImageSize
	Proxy   globals.ProxyConfig
	Options *adaptercommon.ImageOptions
}

func (c *ChatInstance) GetImageEndpoint() string {
	return fmt.Sprintf("%s/v1/images/generations", c.GetEndpoint())
}

func isGPTImageModel(model string) bool {
	m := strings.ToLower(model)
	return strings.Contains(m, "gpt-image") || strings.Contains(m, "chatgpt-image")
}

func isGrokImageModel(model string) bool {
	return strings.HasPrefix(strings.ToLower(model), "grok-imagine")
}

// buildImageRequest shapes the request for each image model family.
//   - GPT image models (gpt-image-2, gpt-image-2.6-*, ...): always return
//     base64; response_format is unsupported. 1024x1024 is a standard size.
//   - xAI grok-imagine models: no size parameter (they use aspect_ratio and
//     resolution); ask for b64_json because returned URLs are temporary.
//   - Retired DALL-E models keep their original sizes.
//
// Options from the images API (size, quality, background, output format)
// are passed on for GPT image and DALL-E 3 models; Grok takes none of them.
func buildImageRequest(model, prompt string, options *adaptercommon.ImageOptions) ImageRequest {
	request := ImageRequest{Model: model, Prompt: prompt, N: 1}

	switch {
	case isGrokImageModel(model):
		request.ResponseFormat = "b64_json"
		return request
	case isGPTImageModel(model), model == globals.Dalle3:
		request.Size = ImageSize1024
	default:
		request.Size = ImageSize512
	}

	if options != nil {
		if options.Size != "" {
			request.Size = ImageSize(options.Size)
		}
		request.Quality = options.Quality
		if isGPTImageModel(model) {
			request.Background = options.Background
			request.OutputFormat = options.OutputFormat
		}
	}
	return request
}

// CreateImageRequest creates an image from a prompt and returns the image
// url, its base64 data (one of them is set) and the upstream token usage
// when the API reports it.
func (c *ChatInstance) CreateImageRequest(props ImageProps) (string, string, *globals.TokenUsage, error) {
	res, err := utils.Post(
		c.GetImageEndpoint(),
		c.GetHeader(),
		buildImageRequest(props.Model, props.Prompt, props.Options),
		props.Proxy,
	)
	if err != nil {
		return "", "", nil, err
	}
	return parseImageResponse(res)
}

// parseImageResponse reads an images API response (generations or edits).
func parseImageResponse(res interface{}) (string, string, *globals.TokenUsage, error) {
	if res == nil {
		return "", "", nil, errors.New("openai error: empty image response")
	}

	data := utils.MapToStruct[ImageResponse](res)
	if data == nil {
		return "", "", nil, errors.New("openai error: cannot parse response")
	} else if data.Error.Message != "" {
		return "", "", nil, errors.New(data.Error.Message)
	} else if len(data.Data) == 0 {
		return "", "", nil, errors.New("openai error: no image returned")
	}

	var usage *globals.TokenUsage
	if data.Usage != nil && data.Usage.InputTokens != nil && data.Usage.OutputTokens != nil {
		usage = &globals.TokenUsage{
			InputTokens:  data.Usage.InputTokens,
			OutputTokens: data.Usage.OutputTokens,
		}
	}

	if data.Data[0].B64Json != "" {
		return "", data.Data[0].B64Json, usage, nil
	}

	return data.Data[0].Url, "", usage, nil
}

// CreateImage creates an image from the latest prompt and returns it as
// markdown, together with the upstream token usage when available.
//
// GPT image models edit instead when the latest user message carries images:
// ones the user uploaded, or the image generated just before (attached by
// adapter.ClearMessages), so "make the background blue" changes that image.
func (c *ChatInstance) CreateImage(props *adaptercommon.ChatProps) (string, *globals.TokenUsage, error) {
	prompt, images := splitImagePrompt(c.GetLatestPrompt(props))

	var url, b64Json string
	var usage *globals.TokenUsage
	var err error
	if globals.IsImageEditModel(props.Model) && len(images) > 0 {
		url, b64Json, usage, err = c.CreateImageEditRequest(ImageEditProps{
			Model:   props.Model,
			Prompt:  prompt,
			Images:  images,
			Proxy:   props.Proxy,
			Options: props.ImageOptions,
		})
	} else {
		url, b64Json, usage, err = c.CreateImageRequest(ImageProps{
			Model:   props.Model,
			Prompt:  prompt,
			Proxy:   props.Proxy,
			Options: props.ImageOptions,
		})
	}
	// A refusal by the safety system is an error too: returning its text
	// as the answer used to charge it like a picture. As an error the user
	// sees the reason with "not charged", and nothing is billed.
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "safety") {
			return "", nil, fmt.Errorf("图片描述没有通过内容审核，请换个说法再试（image rejected by the safety system: %s）", err.Error())
		}
		return "", nil, err
	}

	if b64Json != "" {
		return utils.GetBase64ImageMarkdown(b64Json), usage, nil
	}

	storedUrl := utils.StoreImage(url)
	return utils.GetImageMarkdown(storedUrl), usage, nil
}

// Image edits (GPT image models).

const (
	maxEditImages     = 4
	maxEditImageBytes = 20 << 20
)

type ImageEditProps struct {
	Model   string
	Prompt  string
	Images  []string // data URLs or https URLs
	Proxy   globals.ProxyConfig
	Options *adaptercommon.ImageOptions
}

func (c *ChatInstance) GetImageEditEndpoint() string {
	return fmt.Sprintf("%s/v1/images/edits", c.GetEndpoint())
}

// splitImagePrompt separates the images in a prompt from its text and drops
// the note that marks images carried from earlier in the conversation. It
// keeps the last maxEditImages images.
func splitImagePrompt(content string) (string, []string) {
	text, images := utils.ExtractImages(content, true)
	text = strings.TrimSpace(strings.ReplaceAll(text, globals.CarriedImageNote, ""))
	if len(images) > maxEditImages {
		images = images[len(images)-maxEditImages:]
	}
	return text, images
}

// loadEditImage reads an image given as a data URL or an https URL. Only
// https is fetched, so plain-http services on the internal network cannot
// be reached through a user's message.
func loadEditImage(source string) (data []byte, mimeType string, err error) {
	if strings.HasPrefix(source, "data:image/") {
		header, payload, ok := strings.Cut(source, ",")
		if !ok {
			return nil, "", errors.New("invalid image data")
		}
		mimeType = strings.TrimSuffix(strings.TrimPrefix(header, "data:"), ";base64")
		data, err = base64.StdEncoding.DecodeString(payload)
		if err != nil {
			return nil, "", err
		}
	} else if strings.HasPrefix(source, "https://") {
		// the shared image fetch (19.71): public addresses only, redirects
		// checked too; this used to follow a redirect into the internal
		// network or the cloud metadata address
		if data, _, err = utils.FetchImage(source); err != nil {
			return nil, "", err
		}
		mimeType = http.DetectContentType(data)
	} else {
		return nil, "", errors.New("unsupported image source")
	}

	if len(data) > maxEditImageBytes {
		return nil, "", errors.New("image is too large")
	}
	switch mimeType {
	case "image/png", "image/jpeg", "image/webp":
		return data, mimeType, nil
	}
	return nil, "", fmt.Errorf("unsupported image type %s", mimeType)
}

// CreateImageEditRequest edits images with a prompt through the images
// edits API and returns like CreateImageRequest. Images that cannot be read
// are skipped; with none left it generates from the prompt instead.
func (c *ChatInstance) CreateImageEditRequest(props ImageEditProps) (string, string, *globals.TokenUsage, error) {
	body := &bytes.Buffer{}
	form := multipart.NewWriter(body)
	_ = form.WriteField("model", props.Model)
	_ = form.WriteField("prompt", props.Prompt)
	_ = form.WriteField("n", "1")
	if o := props.Options; o != nil {
		for name, value := range map[string]string{
			"size": o.Size, "quality": o.Quality, "background": o.Background,
			"output_format": o.OutputFormat, "input_fidelity": o.InputFidelity,
		} {
			if value != "" {
				_ = form.WriteField(name, value)
			}
		}
	}

	field := "image"
	if len(props.Images) > 1 {
		field = "image[]"
	}
	added := 0
	for i, source := range props.Images {
		data, mimeType, err := loadEditImage(source)
		if err != nil {
			globals.Info(fmt.Sprintf("[image] skip edit input: %s (source: %s)", err.Error(), utils.Extract(source, 32, "...")))
			continue
		}
		header := make(textproto.MIMEHeader)
		header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="image-%d.%s"`,
			field, i+1, strings.TrimPrefix(mimeType, "image/")))
		header.Set("Content-Type", mimeType)
		part, err := form.CreatePart(header)
		if err != nil {
			return "", "", nil, err
		}
		if _, err := part.Write(data); err != nil {
			return "", "", nil, err
		}
		added++
	}
	if added == 0 {
		return c.CreateImageRequest(ImageProps{Model: props.Model, Prompt: props.Prompt, Proxy: props.Proxy, Options: props.Options})
	}
	if props.Options != nil && props.Options.Mask != "" {
		data, mimeType, err := loadEditImage(props.Options.Mask)
		if err != nil {
			return "", "", nil, fmt.Errorf("invalid mask: %s", err.Error())
		}
		header := make(textproto.MIMEHeader)
		header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="mask"; filename="mask.%s"`, strings.TrimPrefix(mimeType, "image/")))
		header.Set("Content-Type", mimeType)
		part, err := form.CreatePart(header)
		if err != nil {
			return "", "", nil, err
		}
		if _, err := part.Write(data); err != nil {
			return "", "", nil, err
		}
	}
	if err := form.Close(); err != nil {
		return "", "", nil, err
	}

	headers := c.GetHeader()
	headers["Content-Type"] = form.FormDataContentType()
	var res interface{}
	if err := utils.Http(c.GetImageEditEndpoint(), http.MethodPost, &res, headers, body, []globals.ProxyConfig{props.Proxy}); err != nil {
		return "", "", nil, err
	}
	return parseImageResponse(res)
}
