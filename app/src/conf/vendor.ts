import { Model } from "@/api/types.tsx";

// Which company a model comes from, so lists show each family together
// (all Grok models in one place, even ones added to the market later).

type Vendor = { key: string; label: string; pattern: RegExp };

const vendors: Vendor[] = [
  {
    key: "openai",
    label: "ChatGPT",
    pattern:
      /^(gpt|chatgpt|o\d|dall-?e|whisper|tts|text-embedding|sora|codex|omni-moderation|davinci|babbage)/,
  },
  { key: "anthropic", label: "Claude", pattern: /^claude/ },
  { key: "google", label: "Gemini", pattern: /^(gemini|gemma|imagen|veo)/ },
  { key: "xai", label: "Grok", pattern: /^grok/ },
  { key: "deepseek", label: "DeepSeek", pattern: /^deepseek/ },
  { key: "qwen", label: "通义千问", pattern: /^(qwen|qwq|tongyi)/ },
  { key: "moonshot", label: "Kimi", pattern: /^(moonshot|kimi)/ },
  { key: "zhipu", label: "智谱 GLM", pattern: /^(glm|chatglm|zhipu)/ },
  { key: "meta", label: "Llama", pattern: /^(llama|meta-llama)/ },
  { key: "mistral", label: "Mistral", pattern: /^(mistral|mixtral|codestral)/ },
  { key: "midjourney", label: "Midjourney", pattern: /^(midjourney|mj|niji)/ },
];

export type ModelVendor = { key: string; label: string };

export function modelVendor(model: Pick<Model, "id">): ModelVendor {
  const id = model.id.toLowerCase().replace(/^.*\//, "");
  const found = vendors.find((vendor) => vendor.pattern.test(id));
  if (found) return { key: found.key, label: found.label };
  // unknown: models sharing a name prefix still stay together
  const prefix = id.split(/[-_.:\s]/)[0] || id;
  return { key: `other:${prefix}`, label: "" };
}

// What a model makes: chat first, then pictures, video, and speech/other
// tools, so each company's section reads chat → image → video.
export function modelKind(model: Pick<Model, "id">): number {
  const id = model.id.toLowerCase();
  if (
    /(whisper|tts|transcribe|embedding|moderation|speech|audio|realtime)/.test(
      id,
    )
  )
    return 3;
  if (/(video|sora|veo)/.test(id)) return 2;
  if (
    /(image|dall-?e|imagen|midjourney|niji|flux|stable-diffusion|sdxl)/.test(id)
  )
    return 1;
  return 0;
}

// groupByVendor pulls each company's models together. Companies are ordered
// by where their first chat model sits in the market (so a video model
// added early does not move its company up), and inside a company models go
// chat → image → video → tools, each in market order.
export function groupByVendor<T extends Pick<Model, "id">>(models: T[]): T[] {
  const rank = new Map<string, number>();
  const firstAny = new Map<string, number>();
  const info = models.map((model, index) => {
    const vendor = modelVendor(model).key;
    const kind = modelKind(model);
    if (!firstAny.has(vendor)) firstAny.set(vendor, index);
    if (kind === 0 && !rank.has(vendor)) rank.set(vendor, index);
    return { model, index, vendor, kind };
  });
  const vendorRank = (vendor: string) =>
    rank.get(vendor) ?? firstAny.get(vendor) ?? 0;

  return info
    .sort(
      (a, b) =>
        vendorRank(a.vendor) - vendorRank(b.vendor) ||
        (a.vendor === b.vendor ? 0 : a.vendor < b.vendor ? -1 : 1) ||
        a.kind - b.kind ||
        a.index - b.index,
    )
    .map((item) => item.model);
}

// splitByVendor cuts an already grouped list into labelled sections.
export function splitByVendor<T>(
  items: T[],
  id: (item: T) => string,
): { key: string; label: string; items: T[] }[] {
  const sections: { key: string; label: string; items: T[] }[] = [];
  for (const item of items) {
    const vendor = modelVendor({ id: id(item) });
    const last = sections[sections.length - 1];
    if (last && last.key === vendor.key) last.items.push(item);
    else sections.push({ ...vendor, items: [item] });
  }
  return sections;
}
