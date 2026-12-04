import { Model } from "@/api/types.tsx";

export function getModelFromId(market: Model[], id: string): Model | undefined {
  return market.find((model) => model.id === id);
}

export function isHighContextModel(market: Model[], id: string): boolean {
  const model = getModelFromId(market, id);
  return !!model && model.high_context;
}

// "自动选模型": the website sends each message to the model that suits it
// (backend: manager/automodel.go, which keeps the same defaults).
export const AUTO_MODEL = "auto";

export const autoKinds: { key: string; fallback: string }[] = [
  { key: "code", fallback: "claude-sonnet-5-5" },
  { key: "writing", fallback: "gpt-6.2-sol" },
  { key: "long", fallback: "gemini-4-hydrogen" },
  { key: "simple", fallback: "gpt-6-luna" },
  { key: "general", fallback: "gpt-6.2-sol" },
  // a PDF sent as an original file: only models that read PDFs (19.60)
  { key: "pdf", fallback: "claude-sonnet-5-5" },
];

// GPT and Claude chat models read original PDFs (pages, charts, scans);
// "自动选模型" then picks one of them (backend: pdfCapable).
export function supportsNativePDF(model: string): boolean {
  return model === AUTO_MODEL || /^(gpt-(?!image)|claude-|o\d)/i.test(model);
}
