package manager

import (
	adaptercommon "chat/adapter/common"
	"chat/admin"
	"chat/auth"
	"chat/channel"
	"chat/globals"
	"chat/utils"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

func ImagesRelayAPI(c *gin.Context) {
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

	var form RelayImageForm
	if err := c.ShouldBindJSON(&form); err != nil {
		abortWithErrorResponse(c, fmt.Errorf("invalid request body: %s", err.Error()), "invalid_request_error")
		return
	}

	prompt := strings.TrimSpace(form.Prompt)
	if prompt == "" {
		sendErrorResponse(c, fmt.Errorf("prompt is required"), "invalid_request_error")
		return
	}
	if _, err := imageOptions(form); err != nil {
		sendErrorResponse(c, err, "invalid_request_error")
		return
	}

	db := utils.GetDBFromContext(c)
	user := &auth.User{
		Username: username,
	}

	created := time.Now().Unix()

	if strings.HasSuffix(form.Model, "-official") {
		form.Model = strings.TrimSuffix(form.Model, "-official")
	}

	if err := auth.CheckTokenModel(c, form.Model); err != nil {
		sendErrorResponse(c, err, "permission_error")
		return
	}

	// the prompt goes through the jailbreak and content checks (19.98)
	if blocked := mediaBlocked(db, user, form.Model, prompt, ""); blocked != nil {
		sendBlocked(c, blocked)
		return
	}

	n := 1
	if form.N != nil {
		n = *form.N
	}
	if n < 1 || n > maxImagesPerRequest {
		sendErrorResponse(c, fmt.Errorf("n 要在 1～%d 之间（n must be between 1 and %d）", maxImagesPerRequest, maxImagesPerRequest), "invalid_request_error")
		return
	}

	// one reservation per picture, all made before any is generated, so the
	// balance must cover all of them (19.60: n used to be ignored, always one
	// picture). plan is true only when the user's subscription covers it.
	reservations := make([]imageSlot, 0, n)
	for i := 0; i < n; i++ {
		check, plan, reservation := checkEnableState(db, utils.GetCacheFromContext(c), user, auth.GetTokenID(c), form.Model, []globals.Message{}, nil)
		if check != nil {
			for _, r := range reservations {
				r.reservation.Release(db)
				if r.plan {
					auth.RevertSubscriptionUsage(db, utils.GetCacheFromContext(c), user, form.Model, r.plan)
				}
			}
			if n > 1 {
				check = fmt.Errorf("生成 %d 张图片需要的余额不够：%s", n, check.Error())
			}
			sendErrorResponse(c, check, "quota_exceeded_error")
			return
		}
		reservations = append(reservations, imageSlot{plan: plan, reservation: reservation})
	}
	defer func() {
		for _, r := range reservations {
			r.reservation.Release(db)
		}
	}()

	createRelayImageObject(c, form, prompt, created, user, reservations)
}

// maxImagesPerRequest: the most pictures one request may ask for (n).
const maxImagesPerRequest = 4

type imageSlot struct {
	plan        bool
	reservation *auth.QuotaReservation
	buffer      *utils.Buffer
	hit         bool
	err         error
}

var imageSizePattern = regexp.MustCompile(`^(auto|\d{3,4}x\d{3,4})$`)

// imageOptions checks the optional images API parameters and returns them
// for the adapter (nil when none is set).
func imageOptions(form RelayImageForm) (*adaptercommon.ImageOptions, error) {
	o := &adaptercommon.ImageOptions{
		Size:          strings.TrimSpace(form.Size),
		Quality:       strings.ToLower(strings.TrimSpace(form.Quality)),
		Background:    strings.ToLower(strings.TrimSpace(form.Background)),
		OutputFormat:  strings.ToLower(strings.TrimSpace(form.OutputFormat)),
		InputFidelity: strings.ToLower(strings.TrimSpace(form.InputFidelity)),
		Mask:          form.Mask,
	}
	allowed := map[string][]string{
		"quality":        {"auto", "low", "medium", "high", "standard", "hd"},
		"background":     {"auto", "transparent", "opaque"},
		"output_format":  {"png", "jpeg", "webp"},
		"input_fidelity": {"low", "high"},
	}
	for name, value := range map[string]string{
		"quality": o.Quality, "background": o.Background, "output_format": o.OutputFormat, "input_fidelity": o.InputFidelity,
	} {
		if value != "" && !utils.Contains(value, allowed[name]) {
			return nil, fmt.Errorf("invalid %s %q (allowed: %s)", name, value, strings.Join(allowed[name], ", "))
		}
	}
	if o.Size != "" && !imageSizePattern.MatchString(o.Size) {
		return nil, fmt.Errorf("invalid size %q (for example 1024x1024, 1536x1024 or auto)", o.Size)
	}
	if *o == (adaptercommon.ImageOptions{}) {
		return nil, nil
	}
	return o, nil
}

func getImageProps(form RelayImageForm, messages []globals.Message, buffer *utils.Buffer) *adaptercommon.ChatProps {
	options, _ := imageOptions(form) // checked by the handler
	return adaptercommon.CreateChatProps(&adaptercommon.ChatProps{
		Model:        form.Model,
		Message:      messages,
		MaxTokens:    utils.ToPtr(-1),
		ImageOptions: options,
	}, buffer)
}

func getImageDataFromBuffer(buffer *utils.Buffer) (string, string) {
	return imageDataFromContent(buffer.Read())
}

// imageDataFromContent returns the last image in an image model's markdown
// reply, as a url or as plain base64.
func imageDataFromContent(content string) (string, string) {
	urls := utils.ExtractImagesFromMarkdown(content)
	if len(urls) > 0 {
		return urls[len(urls)-1], ""
	}

	base64Data := utils.ExtractBase64FromMarkdown(content)
	if len(base64Data) > 0 {
		// b64_json is plain base64 in the OpenAI API, without the
		// "data:image/png;base64," prefix of a data URL.
		data := base64Data[len(base64Data)-1]
		if _, payload, ok := strings.Cut(data, ","); ok {
			data = payload
		}
		return "", data
	}

	return "", ""
}

func createRelayImageObject(c *gin.Context, form RelayImageForm, prompt string, created int64, user *auth.User, slots []imageSlot) {
	db := utils.GetDBFromContext(c)
	cache := utils.GetCacheFromContext(c)
	group := auth.GetGroup(db, user)

	messages := []globals.Message{
		{
			Role:    globals.User,
			Content: prompt,
		},
	}

	// each picture is its own request (any image model, any provider); with
	// several they run at the same time and never share the cache (the same
	// prompt would give the same picture back)
	var wg sync.WaitGroup
	for i := range slots {
		wg.Add(1)
		go func(slot *imageSlot) {
			defer wg.Done()
			buffer := utils.NewBuffer(form.Model, messages, channel.ChargeInstance.GetCharge(form.Model))
			slot.buffer = buffer
			hook := func(data *globals.Chunk) error {
				buffer.WriteChunk(data)
				return nil
			}
			if len(slots) == 1 {
				slot.hit, slot.err = channel.NewChatRequestWithCache(cache, buffer, group, getImageProps(form, messages, buffer), hook)
			} else {
				props := getImageProps(form, messages, buffer)
				props.OriginalModel = props.Model // what the cached call sets
				slot.err = channel.NewChatRequest(group, props, hook)
			}
		}(&slots[i])
	}
	wg.Wait()

	var data []RelayImageData
	var lastErr error
	refused := false
	for i := range slots {
		slot := &slots[i]
		admin.AnalyseRequest(form.Model, slot.buffer, slot.err)
		if slot.err != nil {
			auth.RevertSubscriptionUsage(db, cache, user, form.Model, slot.plan)
			if !refused && strings.Contains(slot.err.Error(), "rejected by the safety system") {
				// the provider's safety system refused the prompt: a strike
				// towards the suspension, like a chat refusal (19.98)
				refused = true
				noteSafeguardRefusal(db, user, form.Model, "image", utils.PlainText(prompt))
			}
			if !slot.hit && strings.Contains(slot.err.Error(), "no image returned") {
				// the provider answered 200 with no picture: probably paid,
				// not charged; priced like the picture that was held for
				points := slot.reservation.Amount()
				if points <= 0 {
					points = slot.buffer.GetQuota()
				}
				auth.RecordLoss(db, auth.LossEntry{UserID: user.GetID(db), Model: form.Model, Kind: auth.LossImage, Points: points})
			}
			globals.Warn(fmt.Sprintf("error from chat request api: %s (instance: %s, client: %s)", slot.err, form.Model, c.ClientIP()))
			lastErr = slot.err
			continue
		}
		url, b64Json := getImageDataFromBuffer(slot.buffer)
		if url == "" && b64Json == "" {
			// nothing came back: not charged
			if !slot.hit {
				recordLoss(db, user.GetID(db), auth.LossImage, slot.buffer)
			}
			auth.RevertSubscriptionUsage(db, cache, user, form.Model, slot.plan)
			lastErr = fmt.Errorf("没有生成图片，请换个描述再试（no image generated）")
			continue
		}
		if !slot.hit {
			CollectQuota(c, user, slot.buffer, slot.plan, nil, slot.reservation)
		}
		data = append(data, RelayImageData{Url: url, B64Json: b64Json})
	}

	if len(data) == 0 {
		if lastErr == nil {
			lastErr = fmt.Errorf("没有生成图片，请换个描述再试（no image generated）")
		}
		sendErrorResponse(c, lastErr, "image_generation_error")
		return
	}

	c.JSON(http.StatusOK, RelayImageResponse{
		Created: created,
		Data:    data,
	})
}
