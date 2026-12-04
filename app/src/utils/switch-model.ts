import { Model } from "@/api/types.tsx";
import { ModelHealthMap } from "@/api/model-status.ts";
import { modelKind, modelVendor } from "@/conf/vendor.ts";
import { turnYuan } from "@/utils/money.ts";

// 19.65: when a Claude answer failed on the provider's side (not charged),
// the website offers to answer the same message again with a GPT and a
// Gemini model, one click each, charged at that model's price.

export type SwitchChoice = {
  vendor: string;
  model: Model;
  yuan: number;
};

const switchVendors = ["openai", "google"];

// pickSwitchModels: for GPT and for Gemini, the chat model (not down right
// now) whose price is closest to the failed model's, so the answer is of a
// similar level; the first one in market order when there is no price to
// compare.
export function pickSwitchModels(
  failed: string,
  models: Model[],
  status: ModelHealthMap,
): SwitchChoice[] {
  // a typical chat turn, the same estimate as the model cards
  const target = turnYuan(models.find((m) => m.id === failed)?.price);
  const choices: SwitchChoice[] = [];
  for (const vendor of switchVendors) {
    const candidates = models.filter(
      (m) =>
        m.id !== failed &&
        modelVendor(m).key === vendor &&
        modelKind(m) === 0 &&
        status[m.id] !== "down",
    );
    if (candidates.length === 0) continue;

    let best = candidates[0];
    if (target > 0) {
      let bestDistance = Infinity;
      for (const m of candidates) {
        const yuan = turnYuan(m.price);
        if (yuan <= 0) continue;
        const distance = Math.abs(Math.log(yuan / target));
        if (distance < bestDistance) {
          best = m;
          bestDistance = distance;
        }
      }
    }
    choices.push({ vendor, model: best, yuan: turnYuan(best.price) });
  }
  return choices;
}

export type AutoLine = {
  kind: string; // the kind of message it was taken for
  model: string; // the model that answered
  body: string; // the answer without the first line
};

const autoLinePattern = /^\*自动选择 · ([^*]*) → ([\w.-]+)\*\n*/;

// parseAutoLine reads the first line of an "自动选模型" answer
// (`*自动选择 · kind → model*`); null when there is none.
export function parseAutoLine(content: string): AutoLine | null {
  const match = content.match(autoLinePattern);
  if (!match) return null;
  return {
    kind: match[1],
    model: match[2],
    body: content.slice(match[0].length),
  };
}

// the first line of an "自动选模型" answer names the model that answered
export function answeredModel(content: string, selected: string): string {
  return parseAutoLine(content)?.model ?? selected;
}
