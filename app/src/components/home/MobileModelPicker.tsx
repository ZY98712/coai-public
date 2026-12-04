import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { useDispatch, useSelector } from "react-redux";
import { Check, ChevronDown, Kanban, Shuffle } from "lucide-react";
import {
  selectModel,
  selectModelList,
  selectSupportModels,
  setModel,
} from "@/store/chat.ts";
import { Model } from "@/api/types.tsx";
import { modelEvent } from "@/events/model.ts";
import { AUTO_MODEL } from "@/conf/model.ts";
import { groupByVendor, splitByVendor } from "@/conf/vendor.ts";
import { isVideoModel } from "@/conf/video.ts";
import { timesBilling } from "@/admin/charge.ts";
import { formatTurnYuan, formatYuan, turnYuan } from "@/utils/money.ts";
import { useModelStatus } from "@/api/model-status.ts";
import { useChooseModel } from "@/components/home/ModelArea.tsx";
import MobileSheet from "@/components/home/MobileSheet.tsx";
import ModelAvatar from "@/components/ModelAvatar.tsx";
import { cn } from "@/components/ui/lib/utils.ts";

// The phone's model picker (19.82): a button next to the "+" of the chat
// input (and the title of the top bar) opens a panel where the models are
// grouped: "常用" (starred models, else the site's default ones) and one tab
// per company. A tap on a tab shows only that company's few models, so
// nobody has to scroll through the whole list.

const CommonTab = "common";

// price: what a normal chat turn costs, or the price of a picture / a second
// of video; "" when the model has no price
function priceNote(model: Model, t: ReturnType<typeof useTranslation>["t"]) {
  const price = model.price;
  if (!price) return "";
  if (model.free) return t("mobile-model.free");
  const turn = turnYuan(price);
  if (turn > 0) return t("mobile-model.turn", { price: formatTurnYuan(turn) });
  if (price.type === timesBilling && price.output > 0)
    return t(
      isVideoModel(model.id) ? "mobile-model.second" : "mobile-model.time",
      { price: formatYuan(price.output / 10) },
    );
  return "";
}

type MobileModelPickerProps = {
  variant: "chip" | "title";
  className?: string;
};

function MobileModelPicker({ variant, className }: MobileModelPickerProps) {
  const { t } = useTranslation();
  const dispatch = useDispatch();
  const choose = useChooseModel();
  const model = useSelector(selectModel);
  const supportModels = useSelector(selectSupportModels);
  const starred = useSelector(selectModelList);
  const health = useModelStatus();
  const [open, setOpen] = useState(false);
  // the panel is only built once it has been opened (two pickers, the top
  // bar and the input, share the page)
  const [mounted, setMounted] = useState(false);
  const [tab, setTab] = useState(CommonTab);

  // buttons elsewhere ("换回 GPT 聊天", "换成 GPT-6 Luna") switch the model
  modelEvent.bind((target: string) => {
    if (supportModels.find((m) => m.id === target) && model !== target)
      dispatch(setModel(target));
  });

  const auto = model === AUTO_MODEL;
  const current = useMemo(
    () => supportModels.find((m) => m.id === model) || supportModels[0],
    [supportModels, model],
  );

  const common = useMemo(() => {
    const list = starred.length
      ? supportModels.filter((m) => starred.includes(m.id))
      : supportModels.filter((m) => m.default);
    return list.length ? list : supportModels.slice(0, 6);
  }, [supportModels, starred]);

  const sections = useMemo(
    () => splitByVendor(groupByVendor(supportModels), (m) => m.id),
    [supportModels],
  );

  const shown =
    tab === CommonTab
      ? common
      : sections.find((section) => section.key === tab)?.items || common;

  // opening shows the company of the current model (its alternatives)
  const openPicker = () => {
    const own = sections.find((section) =>
      section.items.some((m) => m.id === model),
    );
    setTab(!auto && own && sections.length > 1 ? own.key : CommonTab);
    (document.activeElement as HTMLElement | null)?.blur?.();
    if (mounted) setOpen(true);
    else {
      // built closed first, so it still slides up the first time
      setMounted(true);
      requestAnimationFrame(() => requestAnimationFrame(() => setOpen(true)));
    }
  };

  const pick = (value: string) => {
    if (choose(value)) setOpen(false);
  };

  const name = auto ? t("auto.name") : current?.name || t("model");
  const status = !auto && current ? health[current.id] : undefined;

  return (
    <>
      {variant === "chip" ? (
        <button
          className={cn("m-icon-btn m-model-btn", open && "active", className)}
          onClick={openPicker}
          aria-label={t("mobile-model.choose", { name })}
          title={name}
        >
          {auto || !current ? (
            <Shuffle className={`h-4 w-4 text-violet-500`} />
          ) : (
            <ModelAvatar model={current} size={22} />
          )}
          {status && (
            <span
              className={cn(
                "m-model-dot",
                status === "down" ? "bg-red-500" : "bg-amber-500",
              )}
            />
          )}
        </button>
      ) : (
        <button
          className={cn("model-chip m-topbar-model", className)}
          onClick={openPicker}
          title={t("model")}
        >
          {auto || !current ? (
            <Shuffle className={`h-4 w-4 shrink-0 text-violet-500`} />
          ) : (
            <ModelAvatar model={current} size={16} className={`shrink-0`} />
          )}
          <span className={`model-chip-name`}>{name}</span>
          {status && (
            <span
              className={cn(
                "h-1.5 w-1.5 shrink-0 rounded-full",
                status === "down" ? "bg-red-500" : "bg-amber-500",
              )}
            />
          )}
          <ChevronDown className={`h-3 w-3 shrink-0 opacity-60`} />
        </button>
      )}

      {mounted && (
        <MobileSheet
          open={open}
          onOpenChange={setOpen}
          title={t("mobile-model.title")}
        >
          <div className={`flex flex-col gap-3 px-4 pb-2`}>
            <button
              className={cn("m-model-auto", auto && "active")}
              onClick={() => pick(AUTO_MODEL)}
            >
              <Shuffle
                className={`h-8 w-8 shrink-0 rounded-full bg-violet-500/10 p-1.5 text-violet-500`}
              />
              <span className={`flex min-w-0 flex-1 flex-col text-left`}>
                <span className={`text-[15px] font-medium`}>
                  {t("auto.name")}
                </span>
                <span className={`text-xs text-muted-foreground`}>
                  {t("mobile-model.auto-desc")}
                </span>
              </span>
              {auto && <Check className={`h-4 w-4 shrink-0 text-primary`} />}
            </button>

            <div className={`m-model-tabs`} role="tablist">
              <button
                role="tab"
                aria-selected={tab === CommonTab}
                className={cn("m-model-tab", tab === CommonTab && "active")}
                onClick={() => setTab(CommonTab)}
              >
                {t(starred.length ? "starred" : "mobile-model.common")}
              </button>
              {sections.map((section) => (
                <button
                  key={section.key}
                  role="tab"
                  aria-selected={tab === section.key}
                  className={cn("m-model-tab", tab === section.key && "active")}
                  onClick={() => setTab(section.key)}
                >
                  {section.label || t("vendor-other")}
                  <span className={`m-model-count`}>
                    {section.items.length}
                  </span>
                </button>
              ))}
            </div>

            <div className={`grid grid-cols-2 gap-2`} role="tabpanel">
              {shown.map((item) => {
                const selected = !auto && item.id === model;
                const note = priceNote(item, t);
                const itemStatus = health[item.id];
                return (
                  <button
                    key={item.id}
                    className={cn("m-model-item", selected && "active")}
                    onClick={() => pick(item.id)}
                  >
                    <ModelAvatar
                      model={item}
                      size={28}
                      className={`shrink-0`}
                    />
                    <span className={`flex min-w-0 flex-1 flex-col text-left`}>
                      <span
                        className={`line-clamp-2 break-words text-[13px] font-medium leading-tight`}
                      >
                        {item.name}
                      </span>
                      {(note || itemStatus) && (
                        <span
                          className={cn(
                            "truncate text-[11px]",
                            itemStatus === "down"
                              ? "text-red-600 dark:text-red-400"
                              : itemStatus
                              ? "text-amber-700 dark:text-amber-400"
                              : "text-muted-foreground",
                          )}
                        >
                          {itemStatus ? t(`model-status.${itemStatus}`) : note}
                        </span>
                      )}
                    </span>
                    {selected && (
                      <Check className={`h-4 w-4 shrink-0 text-primary`} />
                    )}
                  </button>
                );
              })}
            </div>

            <button
              className={`flex flex-row items-center justify-center gap-1.5 py-1 text-sm text-primary`}
              onClick={() => pick("market")}
            >
              <Kanban className={`h-4 w-4`} />
              {t("mobile-model.market")}
            </button>
          </div>
        </MobileSheet>
      )}
    </>
  );
}

export default MobileModelPicker;
