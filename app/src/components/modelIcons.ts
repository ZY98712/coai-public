// The provider icons (19.77): a large library (it brings its own styling
// code), loaded on its own after the page shows instead of with it.
import React from "react";
import {
  Claude,
  Gemini,
  Gemma,
  OpenAI,
  Spark,
  Qwen,
  Baichuan,
  ByteDance,
  Meta,
  Copilot,
  Hunyuan,
  Midjourney,
  Stability,
  Moonshot,
  LLaVA,
  DeepSeek,
  Grok,
  Minimax,
  Mistral,
  Dalle,
  Rwkv,
  Cloudflare,
  Cohere,
  Fireworks,
  Groq,
  OpenRouter,
  Perplexity,
  GithubCopilot,
  Suno,
  Qingyan,
  Azure,
  Coze,
  Dify,
} from "@lobehub/icons";
import type { IconAvatarProps } from "@lobehub/icons";

export const builtinAvatars: Record<
  string,
  React.ExoticComponent<IconAvatarProps>
> = {
  openai: OpenAI.Avatar,
  "gpt-3.5": OpenAI.Avatar,
  "gpt-4": OpenAI.Avatar,
  dalle: Dalle.Avatar,
  "dall-e": Dalle.Avatar,

  azure: Azure.Avatar,

  claude: Claude.Avatar,
  anthropic: Claude.Avatar,

  gemini: Gemini.Avatar,
  palm: Gemma.Avatar,
  gemma: Gemma.Avatar,
  "chat-bison": Gemma.Avatar, // "chat-bision" is a typo, but we need to keep it for compatibility
  google: Gemini.Avatar,

  glm: Qingyan.Avatar,
  zhipu: Qingyan.Avatar,

  spark: Spark.Avatar,

  tongyi: Qwen.Avatar,
  qwen: Qwen.Avatar,

  baichuan: Baichuan.Avatar,

  byte: ByteDance.Avatar,
  bytedance: ByteDance.Avatar,
  skylark: ByteDance.Avatar,

  meta: Meta.Avatar,
  llama: Meta.Avatar,

  bing: Copilot.Avatar,

  hunyuan: Hunyuan.Avatar,

  midjourney: Midjourney.Avatar,

  stability: Stability.Avatar,
  "stable-diffusion": Stability.Avatar,
  stablediffusion: Stability.Avatar,
  sd: Stability.Avatar,

  moonshot: Moonshot.Avatar,
  kimi: Moonshot.Avatar,

  llava: LLaVA.Avatar,

  deepseek: DeepSeek.Avatar,
  "deep-seek": DeepSeek.Avatar,

  coze: Coze.Avatar,

  dify: Dify.Avatar,

  grok: Grok.Avatar,
  minimax: Minimax.Avatar,
  abab: Minimax.Avatar,
  mistral: Mistral.Avatar,

  rwkv: Rwkv.Avatar,

  cf: Cloudflare.Combine,
  cloudflare: Cloudflare.Combine,

  command: Cohere.Avatar,
  cohere: Cohere.Avatar,

  firework: Fireworks.Avatar,

  groq: Groq.Avatar,

  router: OpenRouter.Avatar,

  perplexity: Perplexity.Avatar,

  copilot: GithubCopilot.Avatar,

  suno: Suno.Avatar,
};

export function findAvatar(id: string): React.ExoticComponent<IconAvatarProps> {
  const key = Object.keys(builtinAvatars).find((key) => id.includes(key));
  return key ? builtinAvatars[key] : OpenAI.Avatar;
}
