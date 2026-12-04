// Recommended model introductions for the "explore models" page (19.111).
// The admin's "fill in recommended introductions" button in the model market
// copies these into the form; nothing changes until the admin saves.
//
// The price shows on each card already, so these say what a model is for,
// how it compares with its neighbours (prices as of 2026-12-04: points per
// 1K tokens, see /api/v1/charge) and the caveats a user would want to know.
export const recommendedDescriptions: Record<string, string> = {
  // OpenAI
  "gpt-6-luna":
    "GPT 经济款｜本站最便宜的聊天模型之一（与 claude-haiku-5-5 同价）。问答、翻译、总结、改文案又快又省；难题和写代码建议换 gpt-6.2-sol。支持看图、读 PDF；超 27.2 万 Token 加价。",
  "gpt-6.1-terra":
    "GPT 实惠款｜比 Luna 更聪明，价格只有 gpt-6.2-sol 的一半。日常问答、写文案、整理资料都够用，想省钱又觉得 Luna 不够用时选它。支持看图、读 PDF；超 27.2 万 Token 加价。",
  "gpt-6.2-sol":
    "GPT 日常主力｜不知道选哪个就先用它，写作、翻译、分析、写代码都很稳。与 claude-sonnet-5-5 同价，Codex 一键接入（codex-coai）默认模型。支持看图、读 PDF；超 27.2 万 Token 加价。",
  "gpt-6.2-astra":
    "GPT 顶级款｜OpenAI 旗舰模型，专攻高难推理、大型代码和专业长文。价格是 gpt-6.2-sol 的 4 倍，Sol 搞不定再切它。支持看图、读 PDF；超 27.2 万 Token 加价。",

  // Anthropic
  "claude-haiku-5-5":
    "Claude 经济款｜便宜、响应快（与 gpt-6-luna 同价），适合翻译、整理资料、简单问答和批量小任务。注意单次输入超 10 万 Token 价格 ×5，长文档和长任务用 Sonnet 更划算。支持看图、读 PDF。",
  "claude-sonnet-5-5":
    "Claude 日常主力｜写代码首选，写功能、改 Bug 及 Claude Code 等智能体任务都推荐它，写作和分析同样很强。Claude Code 一键接入（claude-coai）默认模型。支持看图、读 PDF。",
  "claude-opus-5-5":
    "Claude 强力款｜适合棘手难题、大型重构、复杂推理和专业长文。价格是 Sonnet 的 2 倍，日常建议用 Sonnet，卡住的那一步再切它。支持看图、读 PDF。",
  "claude-fable-5-2":
    "Claude 顶级款｜Anthropic 目前开放的最强模型，专攻极限推理和长时间复杂任务（思考耗时更长）。价格是 Opus 的 2 倍，Opus 不够用再试它。支持看图、读 PDF。",

  // xAI
  "grok-4.7":
    "Grok 主力款｜xAI 新一代主力模型，写作、分析、写代码都能胜任。输入价与 gpt-6.2-sol 相同，输出价便宜四成，生成长回答更划算。支持看图；单次满 20 万 Token 价格 ×2。",
  "grok-4.3":
    "Grok 实惠款｜输出价不到 grok-4.7 的一半，日常问答、整理资料、简单写作够用。支持看图；单次满 20 万 Token 价格 ×2。",

  // Google (thinking is billed as output)
  "gemini-3.5-flash-lite":
    "Gemini 经济款｜Gemini 系列最便宜、速度快，适合整理资料、翻译和简单问答；想进一步省钱可选 gpt-6-luna。支持看图；思考过程按输出计费。",
  "gemini-3.8-flash":
    "Gemini 实惠款｜Flash 系列里最聪明、性价比高，日常问答、写作、读长文档都不错。提示：2027 年 1 月 1 日起官方涨价，届时与 gemini-4-hydrogen 同价。支持看图；思考过程按输出计费。",
  "gemini-4-hydrogen":
    "Gemini 4 主力款｜Gemini 系列推荐首选，写代码、写作、分析又快又省，价格比 gpt-6.2-sol 低四分之一。Gemini CLI 一键接入（gemini-coai）默认模型。支持看图；思考过程按输出计费。",
  "gemini-4-neon":
    "Gemini 4 强力款｜复杂编程、分析和科研任务完成得又快又好，价格是 Hydrogen 的 2 倍。支持看图；思考过程按输出计费。",
  "gemini-4-carbon":
    "Gemini 4 顶级款｜最强推理，专攻复杂工程、数学和科学难题。与 claude-opus-5-5 同价，Neon 不够用再换它。支持看图；思考过程按输出计费。",

  // Images
  "gpt-image-2.6-sunburst":
    "GPT 画图·精细款｜细节更丰富，多轮修改一致性更好，适合出成品图。支持传图修改，也能直接说“背景换成……”微调上一张。1024×1024 约 ¥0.67/张，尺寸越大、画面越复杂越贵。",
  "gpt-image-2.6-flare":
    "GPT 画图·快速款｜出图更快，海报和商品图排版更出色，支持传图修改。与 Sunburst 同价（1024×1024 约 ¥0.67/张，随尺寸和复杂度浮动）。",
  "grok-imagine-image":
    "Grok 画图·便宜款｜固定 ¥0.25/张，适合低成本试构图、出草图，满意后再换高阶模型出精图。",
  "grok-imagine-image-2.0":
    "Grok 画图·新一代｜固定 ¥0.51/张（旧版 grok-imagine-image 便宜一半）。同一段提示词建议两个都试试，挑更合心意的效果。",

  // Video (per second, by resolution)
  "grok-imagine-video-1.5-lite":
    "Grok 视频·省钱款｜本站最便宜的视频模型，建议先用它试效果。默认 6 秒 720p（约 ¥2.3），最高 1080p、最长 15 秒，上传图片就能让它动起来。",
  "grok-imagine-video-1.5":
    "Grok 视频·高质量款｜xAI 新一代视频模型，最高 1080p、最长 15 秒，支持传图生视频。720p 每秒价格约是 1.5-lite 的 4.7 倍，建议先用 Lite 试好效果再切它出成片。",
  "grok-imagine-video":
    "Grok 视频·旧版｜最高 720p、最长 15 秒。720p 每秒价格反而是 1.5-lite 的 2 倍多，一般建议直接选 1.5 系列。",
};
