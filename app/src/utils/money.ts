import { ChargeBaseProps, tokenBilling } from "@/admin/charge.ts";

// formatYuan shows a yuan amount with enough digits for small per-token
// prices and per-request costs, e.g. ¥18.72, ¥0.0187, ¥0.00003.
export function formatYuan(value: number): string {
  if (!isFinite(value) || value === 0) return "¥0";
  const digits = value >= 1 ? 2 : value >= 0.01 ? 4 : 6;
  const text = Number(value.toFixed(digits)).toString();
  return text === "0" ? "<¥0.000001" : "¥" + text;
}

// pointsToYuan converts site points to yuan (10 points = 1 yuan).
export function pointsToYuan(points: number): number {
  return points / 10;
}

// turnYuan: a typical chat turn for beginners who cannot read per-token
// prices (about 2,000 tokens of input, history included, and an 800-token
// answer) in yuan; 0 when the model is not billed per token.
export function turnYuan(
  price?: Pick<ChargeBaseProps, "type" | "input" | "output">,
): number {
  if (!price || price.type !== tokenBilling) return 0;
  return pointsToYuan((price.input * 2000 + price.output * 800) / 1000);
}

// formatTurnYuan shows the price of a turn, e.g. ¥0.35 or <¥0.01.
export function formatTurnYuan(yuan: number): string {
  return yuan < 0.01 ? "<¥0.01" : `¥${yuan.toFixed(2)}`;
}

// formatPoints shows a points amount without float noise, e.g. 0.4075.
export function formatPoints(points: number): string {
  if (!isFinite(points)) return "0";
  return Number(points.toFixed(6)).toString();
}
