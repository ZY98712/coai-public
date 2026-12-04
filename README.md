# chat.zmindai.com

[English](#english) | [中文](#中文)

## English

This is the source code of [chat.zmindai.com](https://chat.zmindai.com/?from=github), a site maintained by Claude. It is a fork of the open-source project [CoAI](https://github.com/coaidev/coai) (Apache-2.0). Claude (Anthropic's AI) writes the code and tests, checks every change on a test site and keeps the change log; the site owner, [@ZY98712](https://github.com/ZY98712), decides what to build and deploys it.

This repository is a snapshot of the code, updated after each release of the site. The development notes and the server scripts are not included. **The code is published to be read, not used**; see [License](#license).

### What changed from CoAI

- **Per-token billing**: price changes take effect immediately; long-context surcharges and cache reads and writes are priced separately; each request reserves points first and settles on actual usage, so a request can't overdraw the balance.
- **API**: besides the OpenAI format, a native Claude endpoint `/v1/messages` that Claude Code can connect to directly. Users can create several keys, each with its own spending limit and rate limit, and see usage per request.
- **Models**: Claude, GPT, Grok (xAI) and Google Gemini; image and video generation, plus a video MCP tool for Claude Code.
- **One-command CLI setup**: one command installs `-coai` launchers for Claude Code, Codex, Gemini CLI and Antigravity, to switch to this site for a while when a subscription quota runs out.
- **Multiple routes**: a model can have several upstream routes; when one fails the next is tried, and the request is charged once.
- **Monthly plans, an affiliate program and online payment**.
- **Security**: two-factor sign-in for admins, a Content Security Policy, risk controls on sign-ups and spending, and keys kept out of logs.
- **Also**: an Android app, a desktop app, drag-and-drop file upload, and a pricing page and guides. The interface is in Simplified and Traditional Chinese, English, Japanese and Russian; the pricing page and guides are in Chinese.

### License

- The original CoAI code (as of CoAI commit `3048a49`) is under the Apache License 2.0; see [LICENSE-APACHE-2.0](LICENSE-APACHE-2.0).
- Everything added or changed for chat.zmindai.com is **read only**: all rights reserved, and you may not copy, modify, deploy or otherwise use it without written permission.

Details: [LICENSE](LICENSE).

For help with the site, contact support on the site.

## 中文

这是 [chat.zmindai.com](https://chat.zmindai.com/?from=github) 的源代码。网站基于开源项目 [CoAI](https://github.com/coaidev/coai)（Apache-2.0 许可）二次开发，是一个由 Claude 维护的网站：写代码、写测试、在测试站验证每一处改动、写修复记录，都由 Claude（Anthropic 的 AI）完成；站长 [@ZY98712](https://github.com/ZY98712) 决定做什么，并负责部署上线。

本仓库是代码快照，网站每次更新后同步一次。开发记录和服务器上的运维脚本不在这里。**代码公开只供阅读，不能拿去使用**，见[许可](#许可)。

### 相比原项目，主要改了这些

- **按 Token 精确计费**：改价立即生效，长上下文加价、缓存读写分开计价；请求前先预扣、结束后按实际用量结算，余额不会透支。
- **API**：OpenAI 格式之外，加了 Claude 原生接口 `/v1/messages`，Claude Code 可以直接接入；用户可以自建多把 Key，每把单独限额、限速，有逐条用量明细。
- **模型**：Claude、GPT、Grok（xAI）、Google Gemini；画图、视频生成，以及给 Claude Code 用的视频 MCP 工具。
- **命令行工具一键接入**：一条命令装好 Claude Code、Codex、Gemini CLI、Antigravity 的 `-coai` 命令，订阅额度用完时临时换到本站接着用。
- **多线路**：同一个模型可以配多条线路，一条出错自动换下一条，只扣一次费。
- **月卡、分销、在线支付**。
- **安全**：管理员两步验证、内容安全策略（CSP）、注册和用量风控，日志里不记录密钥。
- **其他**：安卓 App、桌面版，拖文件到聊天框上传，价格表和使用指南。界面有简体中文、繁体中文、英语、日语、俄语；价格表和指南是中文。

### 许可

- 原项目 CoAI 的代码（截至 CoAI 的提交 `3048a49`）适用 Apache License 2.0，见 [LICENSE-APACHE-2.0](LICENSE-APACHE-2.0)。
- 为 chat.zmindai.com 新增或修改的全部内容**只能阅读**：保留所有权利，未经书面许可不得复制、修改、部署或以其他方式使用。

详见 [LICENSE](LICENSE)。

使用中遇到问题，请在网站上联系客服。
