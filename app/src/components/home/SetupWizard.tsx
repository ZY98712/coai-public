import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { Check, Copy, KeyRound, Wand2 } from "lucide-react";
import { Input } from "@/components/ui/input.tsx";
import { Button } from "@/components/ui/button.tsx";
import { cn } from "@/components/ui/lib/utils.ts";
import { copyClipboard } from "@/utils/dom.ts";
import { initialApiKey, KeysChangedEvent, updateApiKey } from "@/api/v1.ts";

// One-click setup: pick the app, copy each field into the box of the same
// name. The pasted key only fills in the commands on this page; it is not
// sent anywhere.

type Field = { label: string; value: string };
type Code = { label: string; text: string };
type App = {
  id: string;
  name: string;
  kind: string;
  steps: string[];
  fields: Field[];
  code?: Code[];
  tips?: string[];
  // a page of the site with the full guide (19.111)
  guide?: { label: string; href: string };
};

const ChatModel = "gpt-6-luna";
const AgentModel = "claude-sonnet-5-5";
const EmbeddingModel = "text-embedding-3-small";

// Gemini CLI's default model in the one-click install (public/coai.sh and
// coai.ps1 write it into its settings)
const GeminiCliModel = "gemini-4-hydrogen";

// the dedicated key the "generate key" button creates (19.110)
const QuickKeyName = "一键接入（Claude Code 等）";
const NeverExpires = "1970-01-01 00:00:00";

function buildApps(
  origin: string,
  key: string,
  zh: boolean,
  hasKey: boolean,
): App[] {
  const v1 = `${origin}/v1`;
  const L = (cn: string, en: string) => (zh ? cn : en);

  // One-click install for Claude Code, Codex, Gemini CLI and Antigravity
  // (19.110): one command adds claude-coai, codex-coai, gemini-coai and
  // agy-coai for the tools on the computer. The key goes in as an argument,
  // not in the address, so it is not in any access log.
  const installStep = L(
    "点上面的「生成 Key」（已经有 Key 就粘贴进去），再复制下面对应系统的命令，粘贴到终端里回车，只需一次。电脑上装了 Claude Code、Codex、Gemini CLI、Antigravity 里的哪几个，就一起装好哪几个。",
    "Click “Generate key” above (or paste yours), then copy the command for your system into a terminal, once. It sets up whichever of Claude Code, Codex, Gemini CLI and Antigravity are installed.",
  );
  const quickCode: Code[] = hasKey
    ? [
        {
          label: "Windows PowerShell",
          text: `$k='${key}'; $u='${origin}'; irm "$u/coai.ps1" | iex`,
        },
        {
          label: "macOS / Linux",
          text: `curl -fsSL ${origin}/coai.sh | sh -s -- ${key} ${origin}`,
        },
      ]
    : [
        {
          label: L("安装命令", "Install command"),
          text: L(
            "先点上面的「生成 Key」，或者把你的 Key 粘贴到上面的框里，这里就会出现安装命令。",
            "Click “Generate key” above or paste your key, and the install commands show up here.",
          ),
        },
      ];
  const keyField = { label: L("API 密钥 / API Key", "API Key"), value: key };
  const models = {
    label: L("模型（先用这几个）", "Models to start with"),
    value: `${ChatModel}, gpt-6.2-sol, ${AgentModel}, claude-haiku-5-5`,
  };
  const embedding = {
    label: L("知识库嵌入模型", "Embedding model"),
    value: EmbeddingModel,
  };

  return [
    {
      id: "quick",
      name: L("额度用完不用等", "Out of quota?"),
      kind: `Claude Code · Codex · Gemini · ${L("反重力", "Antigravity")}`,
      steps: [
        installStep,
        L(
          "装好后，订阅额度用完时，在原来的命令后面加 -coai，就用本站的模型：claude-coai、codex-coai、gemini-coai、agy-coai。平时照常用原来的命令，还是你自己的订阅。",
          "Then, when a subscription runs out, add -coai to the command: claude-coai, codex-coai, gemini-coai, agy-coai. The plain commands keep using your own subscriptions.",
        ),
        L(
          "Claude Code 用完额度时：输入 /exit 退出，再输入 claude-coai -c，接着刚才的对话继续。",
          "Claude Code out of quota: type /exit, then claude-coai -c to continue the same conversation.",
        ),
      ],
      fields: [],
      code: quickCode,
      tips: [
        L(
          `以后新装了工具、或者换了 Key，再运行一次同一条命令。默认模型：Claude Code 和 Antigravity 用 claude-sonnet-5-5，Codex 用 gpt-6.2-sol，Gemini CLI 用 ${GeminiCliModel}；想换就在后面加 --model 模型名（Codex、Gemini CLI 用 -m）。`,
          `Run the same command again after installing another tool or changing the key. Defaults: claude-sonnet-5-5 for Claude Code and Antigravity, gpt-6.2-sol for Codex, ${GeminiCliModel} for Gemini CLI; add --model (-m for Codex and Gemini CLI) to switch.`,
        ),
        L(
          "Claude Code 接着对话时，之前在订阅账号里产生的“思考过程”本站这边用不了，会被自动略过（不报错、不计费），聊过的内容和做过的操作都还在。",
          "When Claude Code continues a conversation, the earlier reasoning made under your subscription can’t be used here and is skipped (no error, not billed); the conversation and the work done stay.",
        ),
        L(
          `卸载：macOS / Linux 运行 curl -fsSL ${origin}/coai.sh | sh -s -- remove；Windows 运行 $k='remove'; $u='${origin}'; irm "$u/coai.ps1" | iex。Windows 上按 Ctrl+C 退出后如果问“终止批处理操作吗(Y/N)”，按 Y 回车就行。`,
          `To remove: curl -fsSL ${origin}/coai.sh | sh -s -- remove on macOS / Linux; $k='remove'; $u='${origin}'; irm "$u/coai.ps1" | iex on Windows. On Windows, answer Y if asked “Terminate batch job (Y/N)?” after Ctrl+C.`,
        ),
      ],
      guide: {
        label: L(
          "完整说明：订阅额度用完，别干等 5 小时 →",
          "Full guide (in Chinese) →",
        ),
        href: "/quota.html",
      },
    },
    {
      id: "cherry",
      name: "Cherry Studio",
      kind: L("聊天 · 知识库", "Chat · knowledge base"),
      steps: [
        L(
          "左下角「设置」→「模型服务」→ 底部「添加」，名称随便填，提供商类型选「OpenAI」。",
          "Settings → Model Provider → Add. Any name; provider type “OpenAI”.",
        ),
        L(
          "把下面的 API 地址、API 密钥分别复制进去，打开右上角的开关。",
          "Paste the API address and key below, then turn the provider on.",
        ),
        L(
          "点「管理」（或「获取模型列表」），把要用的模型点「+」加进来。",
          "Click “Manage” (or fetch the model list) and add the models you want.",
        ),
        L(
          "要用知识库：再加一个模型 text-embedding-3-small，类型选「嵌入」；然后左侧「知识库」→ 添加，嵌入模型选它。",
          "Knowledge base: also add text-embedding-3-small as an embedding model, then create a knowledge base with it.",
        ),
      ],
      fields: [
        { label: L("API 地址", "API address"), value: origin },
        keyField,
        models,
        embedding,
      ],
      tips: [
        L(
          "API 地址不要加 /v1，Cherry Studio 会自己补上。",
          "Don’t add /v1: Cherry Studio adds it itself.",
        ),
      ],
    },
    {
      id: "chatbox",
      name: "Chatbox",
      kind: L("聊天", "Chat"),
      steps: [
        L(
          "「设置」→「模型提供方」→「添加」，名称随便填，API 模式选「OpenAI API 兼容」。",
          "Settings → Model Provider → Add; API mode “OpenAI API Compatible”.",
        ),
        L(
          "按下面依次填 API 域名、API 路径、API 密钥。",
          "Fill in the API host, API path and key below.",
        ),
        L(
          "在「模型」里点「新建」，填模型名（例如 gpt-6-luna），保存后回到对话选择它。",
          "Add a model name (e.g. gpt-6-luna), save, and pick it in a chat.",
        ),
      ],
      fields: [
        { label: L("API 域名", "API host"), value: origin },
        { label: L("API 路径", "API path"), value: "/v1/chat/completions" },
        keyField,
        models,
      ],
    },
    {
      id: "lobe",
      name: "LobeChat",
      kind: L("聊天", "Chat"),
      steps: [
        L(
          "「设置」→「AI 服务商」（或「语言模型」）→「OpenAI」，打开开关。",
          "Settings → AI Providers → OpenAI, turn it on.",
        ),
        L(
          "填 API Key 和 API 代理地址，点「检查」。",
          "Fill in the API key and proxy URL, then click “Check”.",
        ),
        L(
          "点「获取模型列表」，勾选要用的模型。",
          "Fetch the model list and select the models you want.",
        ),
      ],
      fields: [
        keyField,
        { label: L("API 代理地址", "API proxy URL"), value: v1 },
        models,
      ],
    },
    {
      id: "nextchat",
      name: "NextChat",
      kind: L("聊天", "Chat"),
      steps: [
        L(
          "「设置」→ 打开「自定义接口」，模型服务商选「OpenAI」。",
          "Settings → turn on “Custom Endpoint”, provider “OpenAI”.",
        ),
        L("填接口地址和 API Key。", "Fill in the endpoint and API key."),
        L(
          "「自定义模型名」填下面的模型（英文逗号分隔），回到对话选择模型。",
          "Put the models below in “Custom Models” (comma separated).",
        ),
      ],
      fields: [
        { label: L("接口地址", "Endpoint"), value: origin },
        keyField,
        {
          label: L("自定义模型名", "Custom models"),
          value: `+${ChatModel},+gpt-6.2-sol,+${AgentModel},+claude-haiku-5-5`,
        },
      ],
    },
    {
      id: "openwebui",
      name: "Open WebUI",
      kind: L("聊天 · 知识库 · 语音", "Chat · documents · voice"),
      steps: [
        L(
          "「管理员设置」→「外部连接」→ OpenAI API 旁的「+」，填 URL 和 Key，保存。",
          "Admin Settings → Connections → OpenAI API “+”: URL and key.",
        ),
        L(
          "文档 / 知识库：「管理员设置」→「文档」，语义向量模型引擎选 OpenAI，填同样的 URL、Key，模型填 text-embedding-3-small。",
          "Documents: embedding engine OpenAI, same URL and key, model text-embedding-3-small.",
        ),
        L(
          "语音：「管理员设置」→「音频」，语音转文字选 OpenAI、模型 gpt-4o-mini-transcribe（2027-02-26 起改填 gpt-transcribe）；文字转语音选 OpenAI、模型 tts-1（OpenAI 2027-01-06 停用，之后没有可填的朗读模型）。",
          "Audio: STT OpenAI with gpt-4o-mini-transcribe (gpt-transcribe from 2027-02-26); TTS OpenAI with tts-1 (shut down by OpenAI on 2027-01-06, with no replacement on this endpoint).",
        ),
      ],
      fields: [
        { label: "URL", value: v1 },
        keyField,
        embedding,
        {
          label: L("语音转文字模型", "Speech-to-text model"),
          value: "gpt-4o-mini-transcribe",
        },
        { label: L("朗读模型", "Text-to-speech model"), value: "tts-1" },
      ],
    },
    {
      id: "anythingllm",
      name: "AnythingLLM",
      kind: L("知识库", "Documents"),
      steps: [
        L(
          "「设置」→「LLM 首选项」，提供商选「Generic OpenAI」，填 Base URL、API Key、模型名，上下文窗口填 128000。",
          "Settings → LLM: “Generic OpenAI”, Base URL, key, model, context window 128000.",
        ),
        L(
          "「嵌入首选项」选「Generic OpenAI」（或 OpenAI），同样的地址和 Key，模型 text-embedding-3-small。",
          "Embedding: “Generic OpenAI”, same URL and key, model text-embedding-3-small.",
        ),
      ],
      fields: [
        { label: "Base URL", value: v1 },
        keyField,
        { label: L("模型名", "Model"), value: ChatModel },
        embedding,
      ],
    },
    {
      id: "dify",
      name: "Dify",
      kind: L("工作流 · 知识库", "Workflows · knowledge"),
      steps: [
        L(
          "右上角头像 →「设置」→「模型供应商」，安装「OpenAI-API-compatible」。",
          "Settings → Model Providers → install “OpenAI-API-compatible”.",
        ),
        L(
          "「添加模型」：类型 LLM，填模型名称、API Key、API endpoint URL。每个模型加一次。",
          "Add model: type LLM, model name, key, endpoint URL. Once per model.",
        ),
        L(
          "知识库：再加一个类型为 Text Embedding 的模型 text-embedding-3-small。",
          "Knowledge: add text-embedding-3-small as a Text Embedding model.",
        ),
      ],
      fields: [
        { label: "API endpoint URL", value: v1 },
        keyField,
        { label: L("模型名称", "Model name"), value: ChatModel },
        embedding,
      ],
    },
    {
      id: "claude-code",
      name: "Claude Code",
      kind: L("写代码 · 智能体", "Coding agent"),
      steps: [
        installStep,
        L(
          "订阅额度用完时输入 claude-coai，就用本站的模型（默认 claude-sonnet-5-5）。想接着刚才的对话：先输入 /exit 退出，再输入 claude-coai -c。平时照常输入 claude，还是你自己的订阅。",
          "When your subscription limit is reached, run claude-coai (default claude-sonnet-5-5). To continue the same conversation: /exit, then claude-coai -c. Plain claude keeps using your subscription.",
        ),
      ],
      fields: [
        { label: "ANTHROPIC_BASE_URL", value: origin },
        { label: "ANTHROPIC_AUTH_TOKEN", value: key },
      ],
      code: quickCode,
      tips: [
        L(
          "换模型就在后面加 --model，例如 claude-coai --model claude-opus-5-5（Opus 大约贵一倍）。省钱技巧看价格表的「省钱攻略 → 智能体」。",
          "Add --model to switch, e.g. claude-coai --model claude-opus-5-5 (Opus costs about twice as much). See the saving guide on the pricing page.",
        ),
        L(
          "没有订阅、想一直用本站：平时也直接用 claude-coai。VS Code 插件等需要手动设置的，把上面两个值填进环境变量。",
          "No subscription? Just use claude-coai every day. For IDE plugins that need manual setup, put the two values above in environment variables.",
        ),
      ],
    },
    {
      id: "codex",
      name: "Codex",
      kind: L("写代码 · 智能体", "Coding agent"),
      steps: [
        installStep,
        L(
          "ChatGPT 额度用完时输入 codex-coai，就用本站的模型（默认 gpt-6.2-sol，换模型加 -m）。平时照常输入 codex，还是你自己的账号。",
          "When your ChatGPT limit is reached, run codex-coai (default gpt-6.2-sol, -m to switch). Plain codex keeps using your own account.",
        ),
      ],
      fields: [{ label: "base_url", value: v1 }, keyField],
      code: quickCode,
      tips: [
        L(
          "不用改 config.toml：地址和 Key 都在 codex-coai 这个命令里。以前按旧说明在 config.toml 里加过 [model_providers.coai] 的，留着也没关系。",
          "No config.toml changes: the address and key live in the codex-coai command. A [model_providers.coai] block from the old instructions can stay.",
        ),
      ],
    },
    {
      id: "gemini-cli",
      name: "Gemini CLI",
      kind: L("写代码 · 智能体", "Coding agent"),
      steps: [
        installStep,
        L(
          `Google 额度用完时输入 gemini-coai，就用本站的模型（默认 ${GeminiCliModel}，换模型加 -m，例如 gemini-coai -m claude-sonnet-5-5）。平时照常输入 gemini，还是你的 Google 账号。`,
          `When your Google quota runs out, run gemini-coai (default ${GeminiCliModel}; -m to switch, e.g. gemini-coai -m claude-sonnet-5-5). Plain gemini keeps your Google account.`,
        ),
      ],
      fields: [
        { label: "GOOGLE_GEMINI_BASE_URL", value: origin },
        { label: "GEMINI_API_KEY", value: key },
      ],
      code: quickCode,
      tips: [
        L(
          "Gemini CLI 后台的摘要、纠错、读网页等小调用也走本站的 gemini-3.8-flash，按用量扣点。Google 自带的联网搜索在本站用不了（报错，不扣点）。",
          "Gemini CLI’s small background calls (summaries, edit fixes, web fetch) use gemini-3.8-flash here, billed by usage. Google’s built-in search doesn’t work here (fails, not billed).",
        ),
        L(
          "gemini-coai 用单独的 .gemini-coai 文件夹，不动你原来的 Google 登录和设置；原来装的扩展和 MCP 要用的话，加到 .gemini-coai/.gemini/settings.json（再运行安装命令也会保留）。",
          "gemini-coai uses a separate .gemini-coai folder and leaves your Google sign-in alone; add extensions and MCP servers to .gemini-coai/.gemini/settings.json (kept when you install again).",
        ),
      ],
    },
    {
      id: "antigravity",
      name: L("Antigravity（反重力）", "Antigravity"),
      kind: L("写代码 · 智能体", "Coding agent"),
      steps: [
        installStep,
        L(
          "Google 额度用完时输入 agy-coai，就用本站的模型（默认 claude-sonnet-5-5，换模型加 --model，进去后也能用 /model 换）。平时照常输入 agy，还是你的 Google 账号。",
          "When your Google quota runs out, run agy-coai (default claude-sonnet-5-5; --model or /model to switch). Plain agy keeps your Google account.",
        ),
      ],
      fields: [
        { label: "AGY_LLM_GATEWAY_URL", value: origin },
        { label: "AGY_LLM_GATEWAY_API_KEY", value: key },
        { label: "AGY_LLM_GATEWAY_WIRE_PROTOCOL", value: "openai" },
      ],
      code: quickCode,
      tips: [
        L(
          "--effort（思考强度）只对 Google 自己的模型有效，用本站模型时按各模型的默认强度。在 Antigravity 命令行 1.5 版测过；桌面版还没测过。",
          "--effort only works for Google’s own models; this site’s models use their default effort. Tested with the Antigravity CLI 1.5; the desktop app isn’t tested yet.",
        ),
      ],
    },
    {
      id: "cline",
      name: "Cline / Roo Code",
      kind: L("写代码 · 智能体", "Coding agent"),
      steps: [
        L(
          "打开插件设置，API Provider 选「OpenAI Compatible」。",
          "Open the extension settings; API Provider “OpenAI Compatible”.",
        ),
        L(
          "填 Base URL、API Key、Model ID，保存。",
          "Fill in Base URL, API key and model ID.",
        ),
      ],
      fields: [
        { label: "Base URL", value: v1 },
        keyField,
        { label: "Model ID", value: AgentModel },
      ],
      tips: [
        L(
          "也可以选「Anthropic」并勾选自定义地址，填 " +
            origin +
            "（不加 /v1）。",
          "Or choose “Anthropic” with a custom base URL " +
            origin +
            " (no /v1).",
        ),
      ],
    },
    {
      id: "cursor",
      name: "Cursor",
      kind: L("写代码", "Coding"),
      steps: [
        L(
          "「Settings」→「Models」，在 OpenAI API Key 填 Key，打开「Override OpenAI Base URL」填地址，点 Verify。",
          "Settings → Models: OpenAI API key, “Override OpenAI Base URL”, Verify.",
        ),
        L(
          "在模型列表里「Add model」，填要用的模型名。",
          "“Add model” with the model names you want.",
        ),
      ],
      fields: [
        keyField,
        { label: "Override OpenAI Base URL", value: v1 },
        { label: L("模型名", "Model"), value: AgentModel },
      ],
      tips: [
        L(
          "Cursor 的 Tab 补全等部分功能只能用 Cursor 自己的模型。",
          "Some Cursor features (such as Tab) only use Cursor’s own models.",
        ),
      ],
    },
    {
      // blender-mcp (now "mcp-for-blender", github.com/ahujasid/blender-mcp):
      // an MCP server plus a Blender add-on; the AI app runs it locally, the
      // model behind it is reached with this site's key (read 2026-11-20)
      id: "blender",
      name: L("Blender 建模（MCP）", "Blender modeling (MCP)"),
      kind: L("让 AI 在 Blender 里建模", "AI builds models in Blender"),
      steps: [
        L(
          "先按本页的「Claude Code」或「Cherry Studio」把 Key 配好，确认能正常聊天。Blender 要 3.0 以上。",
          "First set up Claude Code or Cherry Studio with your key (see above) and check it chats. Blender 3.0 or newer.",
        ),
        L(
          "装 uv（只需一次）：复制下面对应系统的「装 uv」命令到终端运行，装完关掉终端再打开。",
          "Install uv once with the command for your system, then reopen the terminal.",
        ),
        L(
          "装 Blender 插件：终端运行 uvx mcp-for-blender install-addon。也可以从 GitHub 项目 ahujasid/blender-mcp 下载 addon.py，在 Blender「编辑 → 偏好设置 → 插件 → 安装」选它，勾选启用（名字叫 MCP for Blender）。",
          "Install the Blender add-on: run uvx mcp-for-blender install-addon, or download addon.py from github.com/ahujasid/blender-mcp and install it in Edit → Preferences → Add-ons (enable “MCP for Blender”).",
        ),
        L(
          "打开 Blender，在 3D 视图里按 N 键，右侧选「MCP for Blender」标签，点「Connect to Claude」（新版叫「Start MCP Server」）。",
          "In Blender press N in the 3D view, open the “MCP for Blender” tab and click “Connect to Claude” (newer versions: “Start MCP Server”).",
        ),
        L(
          "把它加到 AI 软件里：Claude Code 运行下面的「加 Blender 工具」命令（输入 claude mcp list 看到 Connected 就好了）；Cherry Studio 在「设置 → MCP → MCP 服务器 → 添加 → 从 JSON 导入」粘贴下面的 JSON，启用服务器，再在智能体的「编辑 → MCP」里勾选它。",
          "Add it to the AI app: in Claude Code run the “add Blender” command (claude mcp list shows Connected); in Cherry Studio use Settings → MCP → MCP servers → Add → Import from JSON, enable it, then tick it under the agent’s Edit → MCP.",
        ),
        L(
          "直接说要建什么，比如「在场景里建一张北欧风的木桌和两把椅子，加上暖色灯光，然后截图给我看」。",
          "Then just say what to build, e.g. “a Nordic wooden table with two chairs and warm lighting, then show me a screenshot”.",
        ),
      ],
      fields: [
        { label: L("MCP 命令", "MCP command"), value: "uvx mcp-for-blender" },
        { label: L("推荐模型", "Suggested model"), value: AgentModel },
      ],
      code: [
        {
          label: L(
            "Windows PowerShell（装 uv）",
            "Windows PowerShell (install uv)",
          ),
          text: `powershell -ExecutionPolicy ByPass -c "irm https://astral.sh/uv/install.ps1 | iex"`,
        },
        {
          label: L("macOS / Linux（装 uv）", "macOS / Linux (install uv)"),
          text: "curl -LsSf https://astral.sh/uv/install.sh | sh",
        },
        {
          label: L(
            "Claude Code（加 Blender 工具）",
            "Claude Code (add Blender)",
          ),
          text: "claude mcp add --transport stdio blender -- uvx mcp-for-blender",
        },
        {
          label: L(
            "Cherry Studio（从 JSON 导入）",
            "Cherry Studio (import JSON)",
          ),
          text: JSON.stringify(
            {
              mcpServers: {
                blender: { command: "uvx", args: ["mcp-for-blender"] },
              },
            },
            null,
            2,
          ),
        },
      ],
      tips: [
        L(
          "同一时间只让一个软件连接 Blender。插件能让 AI 在 Blender 里运行代码，开始前先保存你的文件；插件只在本机监听，不要把它的端口开放到外网。",
          "Connect only one app to Blender at a time. The add-on lets the AI run code in Blender: save your work first, and keep its port on this computer only.",
        ),
        L(
          "AI 每走一步都要调用模型，截图给它看也按图片计费，比普通聊天花得快；用 claude-sonnet-5-5 或 gpt-6.2-sol 就够了，可以先在本页给这把 Key 设个额度上限。",
          "Every step calls the model (screenshots are billed as images), so it costs more than chatting; Sonnet or gpt-6.2-sol is enough, and you can cap the key above.",
        ),
        L(
          "插件默认会匿名上报少量使用情况，不想上报就加环境变量 DISABLE_TELEMETRY=true。Windows 上 Cherry Studio 找不到 uvx 时，把命令改成 cmd、参数改成 /c uvx mcp-for-blender。",
          "The add-on sends minimal anonymous usage by default; set DISABLE_TELEMETRY=true to turn it off. If Cherry Studio on Windows cannot find uvx, use command cmd with args /c uvx mcp-for-blender.",
        ),
      ],
    },
    {
      id: "other",
      name: L("其他软件", "Other apps"),
      kind: L("通用", "Any app"),
      steps: [
        L(
          "软件里找「OpenAI 兼容 / 自定义 OpenAI / OpenAI API」之类的选项，填下面的地址和 Key。",
          "Pick “OpenAI compatible” (or similar) and use the address and key below.",
        ),
        L(
          "只支持 Anthropic（Claude）格式的软件，地址填不带 /v1 的那个。",
          "Apps that only speak the Anthropic format use the address without /v1.",
        ),
        L(
          "填好后先用便宜的 gpt-6-luna 发一句话试试。",
          "Try one message with the cheap gpt-6-luna first.",
        ),
      ],
      fields: [
        { label: L("OpenAI 兼容地址", "OpenAI compatible URL"), value: v1 },
        {
          label: L("Anthropic 兼容地址", "Anthropic compatible URL"),
          value: origin,
        },
        keyField,
        models,
      ],
    },
  ];
}

function CopyRow({ label, value }: Field) {
  const { t } = useTranslation();
  const [done, setDone] = useState(false);
  return (
    <div className={`flex flex-row items-center gap-2 py-1.5`}>
      <span
        className={`w-28 sm:w-40 shrink-0 text-xs text-muted-foreground break-words`}
      >
        {label}
      </span>
      <code
        className={`grow min-w-0 truncate rounded bg-muted px-2 py-1 text-xs`}
      >
        {value}
      </code>
      <Button
        size={`icon-sm`}
        variant={`outline`}
        className={`shrink-0`}
        classNameWrapper={`shrink-0`}
        onClick={async () => {
          await copyClipboard(value);
          setDone(true);
          window.setTimeout(() => setDone(false), 1500);
          if (value.includes("<")) toast.info(t("wizard.replace-key"));
        }}
      >
        {done ? (
          <Check className={`h-3.5 w-3.5`} />
        ) : (
          <Copy className={`h-3.5 w-3.5`} />
        )}
      </Button>
    </div>
  );
}

function CodeBlock({ label, text }: Code) {
  const { t } = useTranslation();
  return (
    <div className={`rounded-md border`}>
      <div
        className={`flex flex-row items-center justify-between border-b px-2.5 py-1 text-xs text-muted-foreground`}
      >
        <span>{label}</span>
        <Button
          size={`sm`}
          variant={`ghost`}
          className={`h-6 px-2 text-xs`}
          onClick={async () => {
            await copyClipboard(text);
            toast.success(t("wizard.copied"));
            if (text.includes("<")) toast.info(t("wizard.replace-key"));
          }}
        >
          <Copy className={`h-3 w-3 mr-1`} />
          {t("wizard.copy")}
        </Button>
      </div>
      <pre className={`overflow-x-auto p-2.5 text-xs leading-relaxed`}>
        {text}
      </pre>
    </div>
  );
}

export default function SetupWizard() {
  const { t, i18n } = useTranslation();
  const zh = i18n.language === "cn" || i18n.language === "tw";
  const [selected, setSelected] = useState("quick");
  const [key, setKey] = useState("");
  const [creating, setCreating] = useState(false);
  const [created, setCreated] = useState(false);
  const origin = window.location.origin;
  const trimmed = key.trim();
  const hasKey = /^sk-[A-Za-z0-9_-]+$/.test(trimmed);
  const shownKey = trimmed || t("wizard.key-placeholder");

  const apps = useMemo(
    () => buildApps(origin, shownKey, zh, hasKey),
    [origin, shownKey, zh, hasKey],
  );
  const app = apps.find((a) => a.id === selected) ?? apps[0];

  // one click: a key of its own for the clients (no limit of its own, the
  // account balance pays; it shows in the key list above, where it can get a
  // limit or be deleted). The full key is only returned when it is created.
  const generate = async () => {
    if (creating) return;
    setCreating(true);
    const resp = await updateApiKey({
      ...initialApiKey,
      id: -1,
      name: QuickKeyName,
      infinite_quota: true,
      expired_at: NeverExpires,
    });
    setCreating(false);
    if (!resp.status || !resp.data?.api_key) {
      toast.error(t("error"), { description: resp.error || "" });
      return;
    }
    setKey(resp.data.api_key);
    setCreated(true);
    window.dispatchEvent(new Event(KeysChangedEvent));
  };

  return (
    <div className={`flex flex-col gap-3 text-sm`}>
      <div className={`flex flex-col gap-1.5`}>
        <span className={`text-xs text-muted-foreground`}>
          {t("wizard.key-label")}
        </span>
        <div className={`flex flex-row gap-2`}>
          <Input
            value={key}
            onChange={(e) => {
              setKey(e.target.value);
              setCreated(false);
            }}
            placeholder={`sk-...`}
            autoComplete={`off`}
            spellCheck={false}
            className={`font-mono text-xs`}
          />
          {!hasKey && (
            <Button
              variant={`default`}
              className={`shrink-0`}
              classNameWrapper={`shrink-0`}
              loading={true}
              onClick={generate}
            >
              <KeyRound className={`h-4 w-4 mr-1`} />
              {zh ? "生成 Key" : "Generate key"}
            </Button>
          )}
        </div>
        {created && (
          <span className={`text-xs text-muted-foreground`}>
            {zh
              ? `已生成专用 Key「${QuickKeyName}」并填好：不单独限额，用账户余额扣点；在上面的 Key 列表里可以给它设上限或删掉。它只在这一页显示，刷新页面后要用的话请重新生成。`
              : `Created the key “${QuickKeyName}” and filled it in: no limit of its own, the account balance pays; set a limit or delete it in the key list above. It is only shown on this page.`}
          </span>
        )}
      </div>

      <div className={`grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 gap-1.5`}>
        {apps.map((a) => (
          <button
            key={a.id}
            className={cn(
              `rounded-md border px-2 py-1.5 text-left transition-colors hover:border-primary/50`,
              a.id === app.id && `border-primary bg-primary/5`,
            )}
            onClick={() => setSelected(a.id)}
          >
            <div className={`text-sm font-medium truncate`}>{a.name}</div>
            <div className={`text-[11px] text-muted-foreground truncate`}>
              {a.kind}
            </div>
          </button>
        ))}
      </div>

      <div className={`rounded-lg border p-3 flex flex-col gap-3`}>
        <div className={`flex flex-row items-center font-medium`}>
          <Wand2 className={`h-4 w-4 mr-1.5`} />
          {app.name}
        </div>
        <ol className={`flex flex-col gap-1.5`}>
          {app.steps.map((step, i) => (
            <li key={i} className={`flex flex-row gap-2`}>
              <span
                className={`flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-primary text-xs font-semibold text-primary-foreground`}
              >
                {i + 1}
              </span>
              <span className={`leading-relaxed`}>{step}</span>
            </li>
          ))}
        </ol>
        <div className={`flex flex-col divide-y`}>
          {app.fields.map((field) => (
            <CopyRow key={field.label} {...field} />
          ))}
        </div>
        {app.code?.map((code) => <CodeBlock key={code.label} {...code} />)}
        {app.tips?.map((tip, i) => (
          <p key={i} className={`text-xs text-muted-foreground`}>
            {tip}
          </p>
        ))}
        {app.guide && (
          <a
            href={app.guide.href}
            target={`_blank`}
            rel={`noopener`}
            className={`text-xs text-primary hover:underline w-fit`}
          >
            {app.guide.label}
          </a>
        )}
      </div>
    </div>
  );
}
