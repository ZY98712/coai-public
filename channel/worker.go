package channel

import (
	"chat/adapter"
	"chat/adapter/claude"
	adaptercommon "chat/adapter/common"
	"chat/globals"
	"chat/monitor"
	"chat/utils"
	"fmt"
	"time"

	"github.com/go-redis/redis/v8"
)

func NewChatRequest(group string, props *adaptercommon.ChatProps, hook globals.Hook) error {
	ticker := ConduitInstance.GetTicker(props.OriginalModel, group)
	if ticker == nil || ticker.IsEmpty() {
		return fmt.Errorf("暂时没有可用的渠道提供模型 %s，请换个模型或联系管理员（cannot find channel for model %s）", props.OriginalModel, props.OriginalModel)
	}

	var err error
	tried := 0
	for !ticker.IsDone() {
		if channel := ticker.Next(); channel != nil {
			if props.NoBackup && claude.IsBackupPlatform(channel.GetType()) {
				continue // the account turned off the backup lines (19.64)
			}
			tried++
			props.Current = 0 // each channel gets its own retries
			if err = adapter.NewChatRequest(channel, props, hook); adapter.IsSkipError(err) {
				// recent outcomes for the owner's alerts and the model list
				// (a cut-off answer or a cancel is not the provider's fault)
				if err == nil {
					monitor.RecordChannel(channel.GetName(), nil)
					monitor.RecordModel(props.OriginalModel, nil)
				}
				return err
			}
			monitor.RecordChannel(channel.GetName(), err)

			globals.Warn(fmt.Sprintf("[channel] caught error %s for model %s at channel %s", err.Error(), props.OriginalModel, channel.GetName()))
		}
	}

	if tried == 0 {
		// only backup lines serve the model and this account turned them
		// off: not the provider's fault, so not recorded as the model
		// failing (it marked the model "故障中" for everyone): 19.67
		return fmt.Errorf("模型 %s 现在只能走备用线路，而你在“我的账户 → 备用线路”里关闭了它（the backup lines are off for this account）", props.OriginalModel)
	}

	globals.Info(fmt.Sprintf("[channel] channels are exhausted for model %s", props.OriginalModel))

	if err == nil {
		err = fmt.Errorf("模型 %s 暂时不可用，请稍后重试（channels are exhausted for model %s）", props.OriginalModel, props.OriginalModel)
	}
	monitor.RecordModel(props.OriginalModel, err)

	return err
}

func PreflightCache(cache *redis.Client, model string, hash string, buffer *utils.Buffer, hook globals.Hook) (int64, bool, error) {
	if !utils.Contains(model, globals.CacheAcceptedModels) {
		return 0, false, nil
	}

	idx := utils.Intn64(globals.CacheAcceptedSize)
	key := fmt.Sprintf("chat-cache:%d:%s", idx, hash)

	raw, err := cache.Get(cache.Context(), key).Result()
	if err != nil {
		return idx, false, nil
	}

	buf, err := utils.UnmarshalString[utils.Buffer](raw)
	if err != nil {
		return idx, false, nil
	}

	data := buf.Read()
	if data == "" {
		return idx, false, nil
	}

	buffer.SetInputTokens(buf.CountInputToken())
	buffer.SetToolCalls(buf.GetToolCalls())
	buffer.SetFunctionCall(buf.GetFunctionCall())

	return idx, true, hook(&globals.Chunk{
		Content:      data,
		FunctionCall: buf.GetFunctionCall(),
		ToolCall:     buf.GetToolCalls(),
	})
}

func StoreCache(cache *redis.Client, hash string, index int64, buffer *utils.Buffer) {
	key := fmt.Sprintf("chat-cache:%d:%s", index, hash)
	raw := utils.Marshal(buffer)
	expire := time.Duration(globals.CacheAcceptedExpire) * time.Second

	cache.Set(cache.Context(), key, raw, expire)
}

func NewChatRequestWithCache(cache *redis.Client, buffer *utils.Buffer, group string, props *adaptercommon.ChatProps, hook globals.Hook) (bool, error) {
	hash := utils.Md5Encrypt(utils.Marshal(props))

	if len(props.OriginalModel) == 0 {
		props.OriginalModel = props.Model
	}

	idx, hit, err := PreflightCache(cache, props.OriginalModel, hash, buffer, hook)
	if hit {
		return true, err
	}

	if err = NewChatRequest(group, props, hook); err != nil {
		return false, err
	}

	// only models with the answer cache on: every answer (prompt, reply,
	// images) used to be written to Redis for an hour and never read (19.67)
	if utils.Contains(props.OriginalModel, globals.CacheAcceptedModels) {
		StoreCache(cache, hash, idx, buffer)
	}
	return false, nil
}

func NewVideoRequestWithCache(_ *redis.Client, buffer *utils.Buffer, group string, props *adaptercommon.VideoProps, hook globals.Hook) (bool, error) {
	// TODO: Implement video request with cache

	if len(props.OriginalModel) == 0 {
		props.OriginalModel = props.Model
	}

	ticker := ConduitInstance.GetTicker(props.OriginalModel, group)
	if ticker == nil || ticker.IsEmpty() {
		return false, fmt.Errorf("暂时没有可用的渠道提供模型 %s，请换个模型或联系管理员（cannot find channel for model %s）", props.OriginalModel, props.OriginalModel)
	}

	var err error
	var times int = 0
	for !ticker.IsDone() {
		if channel := ticker.Next(); channel != nil {
			times++
			props.Current = 0
			props.ChannelID = channel.GetId()
			if err = adapter.NewVideoRequest(channel, props, hook); adapter.IsSkipError(err) {
				// counted for the alerts and the "故障中" mark like chat
				// (19.77); a video the provider started and then lost
				// (timed out) is its failure, a stop is nobody's
				if err == nil || adapter.IsVideoStartedError(err) {
					monitor.RecordChannel(channel.GetName(), err)
					monitor.RecordModel(props.OriginalModel, err)
				}
				globals.Debug(fmt.Sprintf(
					"[channel] calling video request success (channel: %s, user: %s, model: %s, reflected-model: %s, secret: %s)",
					channel.GetName(), props.User, props.OriginalModel, props.Model,
					utils.HideSecret(channel.GetCurrentSecretValue(), 16),
				))
				return false, err
			}

			monitor.RecordChannel(channel.GetName(), err)
			globals.Warn(fmt.Sprintf(
				"[channel] caught error: %s (channel: %s, user: %s, model: %s, reflected-model: %s)",
				err.Error(), channel.GetName(), props.User, props.OriginalModel, props.Model,
			))
		}
	}

	if err == nil {
		err = fmt.Errorf("模型 %s 暂时不可用，请稍后重试（channels are all used up, model: %s）", props.OriginalModel, props.OriginalModel)
	}

	if adapter.IsAvailableError(err) {
		globals.Info(fmt.Sprintf("[channel] request failed: %s (model: %s, user: %s, attempts: %d, all channels are used up)", err.Error(), props.OriginalModel, props.User, times))
		if times > 0 {
			monitor.RecordModel(props.OriginalModel, err)
		}
	}

	return false, err
}
