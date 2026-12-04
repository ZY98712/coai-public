package manager

import (
	"chat/globals"
	"chat/utils"
	"strings"
)

// Image models (GPT image) can only draw. When an image is attached to the
// latest message (one the user uploaded, or the one generated just before)
// and the user asks a question about it instead of asking for a change, an
// edit would redraw almost the same picture and charge for it. Answer with a
// short note instead, without calling the model or charging.

const imageModelQuestionReply = "这是画图模型，只能画图或改图，不能回答关于图片的问题，这次没有扣点。\n\n" +
	"- 想问图片里的内容：在上方把模型切换成 GPT-6、Claude 等对话模型再问，它们能看到这张图。\n" +
	"- 想修改这张图：直接说怎么改，例如“把背景改成蓝色”“换成水彩风格”。\n\n" +
	"This is an image model: it can only draw or edit images. To ask about the picture, switch to a chat model such as GPT-6 or Claude. To change it, say how, e.g. \"make the background blue\". No points were charged."

var questionMarkers = []string{
	"?", "？", "什么", "吗", "哪", "为什么", "怎么样", "多少", "几个", "几只", "几种", "是不是", "有没有",
	"能看到", "看得到", "看见", "描述", "介绍", "分析", "识别", "解释", "说说", "讲讲", "告诉我", "是谁", "品种",
	"what", "which", "who", "why", "how many", "how much", "describe", "is there", "are there",
	"can you see", "do you see", "explain", "tell me", "identify",
}

var editMarkers = []string{
	"画", "生成", "改", "换", "变", "加", "添", "去掉", "去除", "删", "移除", "修", "调", "重新", "再来", "再画",
	"做成", "制作", "设计", "抠", "放大", "缩小", "旋转", "编辑", "扩展", "替换", "合成", "上色", "转成", "弄成",
	"draw", "generate", "make", "change", "add", "remove", "replace", "edit", "turn", "convert",
	"create", "put", "recolor", "redraw", "paint", "render", "erase", "swap", "restyle",
}

func containsAny(text string, markers []string) bool {
	for _, m := range markers {
		if strings.Contains(text, m) {
			return true
		}
	}
	return false
}

// imageModelQuestion returns the note to send when the request is a
// question about an attached image sent to an image model.
func imageModelQuestion(model string, segment []globals.Message) (string, bool) {
	if !globals.IsImageEditModel(model) || len(segment) == 0 {
		return "", false
	}
	last := segment[len(segment)-1]
	if last.Role != globals.User {
		return "", false
	}
	text, images := utils.ExtractImages(last.Content, true)
	if len(images) == 0 {
		return "", false
	}
	text = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(text, globals.CarriedImageNote, "")))
	if text == "" || !containsAny(text, questionMarkers) || containsAny(text, editMarkers) {
		return "", false
	}
	return imageModelQuestionReply, true
}
