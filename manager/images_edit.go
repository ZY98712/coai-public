package manager

import (
	"chat/auth"
	"chat/globals"
	"chat/utils"
	"encoding/base64"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	maxEditUploadBytes = 60 << 20
	maxEditFileBytes   = 20 << 20
	maxEditFiles       = 4
)

// readEditUpload reads one uploaded image and returns it as a data URL.
func readEditUpload(header *multipart.FileHeader) (string, error) {
	if header.Size > maxEditFileBytes {
		return "", fmt.Errorf("image %s is larger than 20 MB", header.Filename)
	}
	file, err := header.Open()
	if err != nil {
		return "", err
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, maxEditFileBytes+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxEditFileBytes {
		return "", fmt.Errorf("image %s is larger than 20 MB", header.Filename)
	}
	mimeType := http.DetectContentType(data)
	switch mimeType {
	case "image/png", "image/jpeg", "image/webp":
	default:
		return "", fmt.Errorf("image %s must be a png, jpeg or webp file", header.Filename)
	}
	return "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

// ImagesEditsRelayAPI is the OpenAI images edits API (/v1/images/edits) for
// GPT image models: multipart form with model, prompt and image (or
// image[]) files, plus optional mask, size, quality, background,
// output_format and input_fidelity. The images go to the model with the
// prompt through the same routing and billing as /v1/images/generations.
func ImagesEditsRelayAPI(c *gin.Context) {
	if globals.CloseRelay {
		abortWithErrorResponse(c, fmt.Errorf("API 接口已关闭（relay api is denied of access）"), "access_denied_error")
		return
	}

	username := utils.GetUserFromContext(c)
	if username == "" {
		abortWithErrorResponse(c, fmt.Errorf("API Key 无效，请检查是否填写正确（access denied for invalid api key）"), "authentication_error")
		return
	}

	if utils.GetAgentFromContext(c) != "api" {
		abortWithErrorResponse(c, fmt.Errorf("access denied for invalid agent"), "authentication_error")
		return
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxEditUploadBytes)
	if err := c.Request.ParseMultipartForm(32 << 20); err != nil {
		sendErrorResponse(c, fmt.Errorf("invalid multipart form (images up to 20 MB each): %s", err.Error()), "invalid_request_error")
		return
	}

	model := strings.TrimSuffix(strings.TrimSpace(c.PostForm("model")), "-official")
	prompt := strings.TrimSpace(c.PostForm("prompt"))
	if model == "" || prompt == "" {
		sendErrorResponse(c, fmt.Errorf("model and prompt are required"), "invalid_request_error")
		return
	}
	if !globals.IsImageEditModel(model) {
		sendErrorResponse(c, fmt.Errorf("model %s does not support image edits; use a GPT image model", model), "invalid_request_error")
		return
	}

	files := append(c.Request.MultipartForm.File["image"], c.Request.MultipartForm.File["image[]"]...)
	if len(files) == 0 {
		sendErrorResponse(c, fmt.Errorf("image is required"), "invalid_request_error")
		return
	}
	if len(files) > maxEditFiles {
		sendErrorResponse(c, fmt.Errorf("at most %d images can be edited at once", maxEditFiles), "invalid_request_error")
		return
	}
	images := make([]string, 0, len(files))
	for _, file := range files {
		image, err := readEditUpload(file)
		if err != nil {
			sendErrorResponse(c, err, "invalid_request_error")
			return
		}
		images = append(images, image)
	}

	form := RelayImageForm{
		Model: model, Prompt: prompt,
		Size: c.PostForm("size"), Quality: c.PostForm("quality"), Background: c.PostForm("background"),
		OutputFormat: c.PostForm("output_format"), InputFidelity: c.PostForm("input_fidelity"),
	}
	if masks := c.Request.MultipartForm.File["mask"]; len(masks) > 0 {
		mask, err := readEditUpload(masks[0])
		if err != nil {
			sendErrorResponse(c, fmt.Errorf("mask: %s", err.Error()), "invalid_request_error")
			return
		}
		form.Mask = mask
	}
	if _, err := imageOptions(form); err != nil {
		sendErrorResponse(c, err, "invalid_request_error")
		return
	}

	if err := auth.CheckTokenModel(c, model); err != nil {
		sendErrorResponse(c, err, "permission_error")
		return
	}

	db := utils.GetDBFromContext(c)
	user := &auth.User{Username: username}
	// the prompt and the first picture go through the jailbreak and content
	// checks (19.98)
	first := ""
	if len(images) > 0 {
		first = images[0]
	}
	if blocked := mediaBlocked(db, user, model, prompt, first); blocked != nil {
		sendBlocked(c, blocked)
		return
	}
	// plan: the user's subscription covers it (see ImagesRelayAPI)
	check, plan, reservation := checkEnableState(db, utils.GetCacheFromContext(c), user, auth.GetTokenID(c), model, []globals.Message{}, nil)
	if check != nil {
		sendErrorResponse(c, check, "quota_exceeded_error")
		return
	}
	defer reservation.Release(db)

	// The OpenAI adapter edits when the prompt carries images.
	content := prompt + "\n\n" + strings.Join(images, "\n")
	createRelayImageObject(c, form, content, time.Now().Unix(), user, []imageSlot{{plan: plan, reservation: reservation}})
}
