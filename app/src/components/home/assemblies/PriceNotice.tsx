import { useState } from "react";
import { useDispatch, useSelector } from "react-redux";
import { useTranslation } from "react-i18next";
import { Coins } from "lucide-react";
import { priceTipSelector, setPriceTip } from "@/store/settings.ts";
import { selectModel, selectSupportModels, setModel } from "@/store/chat.ts";
import { modelKind, modelVendor } from "@/conf/vendor.ts";
import { formatTurnYuan, turnYuan } from "@/utils/money.ts";
import { Button } from "@/components/ui/button.tsx";

// PriceNotice (19.85): picking a chat model that costs at least twice the
// main model per turn (Claude Fable, Claude Opus, GPT-6.2 Astra…) shows
// what a turn costs and offers the everyday model. Only a reminder: the
// model stays chosen. "知道了" hides it for that model, "不再提示" (or the
// settings) turns it off.

const mainModel = "gpt-6.2-sol";
const dearTimes = 2;
const seenKey = "price_tip_seen";

function readSeen(): string[] {
  try {
    const list = JSON.parse(localStorage.getItem(seenKey) || "[]");
    return Array.isArray(list) ? list.filter((m) => typeof m === "string") : [];
  } catch {
    return [];
  }
}

function writeSeen(list: string[]) {
  try {
    localStorage.setItem(seenKey, JSON.stringify(list.slice(-50)));
  } catch {
    // not kept: shown again next time
  }
}

// the everyday model of the same company (Claude Sonnet for Claude models)
function everydayFor(id: string): string {
  return modelVendor({ id }).key === "anthropic"
    ? "claude-sonnet-5-5"
    : mainModel;
}

function PriceNotice() {
  const { t } = useTranslation();
  const dispatch = useDispatch();
  const enabled = useSelector(priceTipSelector);
  const model = useSelector(selectModel);
  const market = useSelector(selectSupportModels);
  const [seen, setSeen] = useState<string[]>(readSeen);

  if (!enabled || seen.includes(model)) return null;
  const current = market.find((m) => m.id === model);
  if (!current || modelKind(current) !== 0) return null;
  const main = market.find((m) => m.id === mainModel);
  const turn = turnYuan(current.price);
  const base = turnYuan(main?.price);
  if (!(turn > 0 && base > 0 && turn >= base * dearTimes)) return null;

  const everyday =
    market.find((m) => m.id === everydayFor(model)) || (main ?? null);
  const times = Math.round((turn / base) * 10) / 10;

  const dismiss = () => {
    const next = [...seen, model];
    setSeen(next);
    writeSeen(next);
  };

  return (
    <div
      className={`flex flex-row flex-wrap items-center gap-x-2 gap-y-1.5 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-1.5 text-xs text-amber-900 dark:text-amber-100`}
    >
      <Coins className={`h-3.5 w-3.5 shrink-0`} />
      <span className={`flex-1 min-w-[12rem]`}>
        {t("price-tip.notice", {
          name: current.name,
          price: formatTurnYuan(turn),
          times,
          everyday: everyday?.name ?? "GPT-6.2",
        })}
      </span>
      <div className={`flex flex-row flex-wrap gap-1.5`}>
        {everyday && everyday.id !== model && (
          <Button
            size={`default-xs`}
            className={`h-6`}
            onClick={() => dispatch(setModel(everyday.id))}
          >
            {t("price-tip.switch", { name: everyday.name })}
          </Button>
        )}
        <Button
          size={`default-xs`}
          variant={`outline`}
          className={`h-6`}
          onClick={dismiss}
        >
          {t("price-tip.ok")}
        </Button>
        <Button
          size={`default-xs`}
          variant={`ghost`}
          className={`h-6`}
          onClick={() => dispatch(setPriceTip(false))}
        >
          {t("price-tip.never")}
        </Button>
      </div>
    </div>
  );
}

export default PriceNotice;
