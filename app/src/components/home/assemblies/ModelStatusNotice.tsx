import { useMemo, useState } from "react";
import { useDispatch, useSelector } from "react-redux";
import { useTranslation } from "react-i18next";
import { AlertTriangle, X } from "lucide-react";
import { selectModel, selectSupportModels, setModel } from "@/store/chat.ts";
import { suggestModel, useModelStatus } from "@/api/model-status.ts";
import { AUTO_MODEL } from "@/conf/model.ts";
import { Button } from "@/components/ui/button.tsx";
import { cn } from "@/components/ui/lib/utils.ts";

// ModelStatusNotice (19.61): the chosen model fails most of its requests
// right now — say so and offer a working one of the same kind. Closing it
// hides it for that model until the page is reloaded.
function ModelStatusNotice() {
  const { t } = useTranslation();
  const dispatch = useDispatch();
  const model = useSelector(selectModel);
  const models = useSelector(selectSupportModels);
  const status = useModelStatus();
  const [closed, setClosed] = useState<string[]>([]);

  const health = model === AUTO_MODEL ? undefined : status[model];
  const name = models.find((m) => m.id === model)?.name ?? model;
  const suggestion = useMemo(
    () => (health ? suggestModel(models, model, status) : ""),
    [health, models, model, status],
  );
  const suggestionName =
    models.find((m) => m.id === suggestion)?.name ?? suggestion;

  if (!health || closed.includes(model)) return null;

  return (
    <div
      className={cn(
        "flex flex-row flex-wrap items-center gap-x-2 gap-y-1.5 rounded-md border px-3 py-1.5 text-xs",
        health === "down"
          ? "border-red-500/40 bg-red-500/10 text-red-900 dark:text-red-100"
          : "border-amber-500/40 bg-amber-500/10 text-amber-900 dark:text-amber-100",
      )}
    >
      <AlertTriangle className={`h-3.5 w-3.5 shrink-0`} />
      <span className={`flex-1 min-w-[12rem]`}>
        {t(`model-status.notice-${health}`, { name })}
      </span>
      <div className={`flex flex-row gap-1.5`}>
        {suggestion && (
          <Button
            size={`default-xs`}
            className={`h-6`}
            onClick={() => dispatch(setModel(suggestion))}
          >
            {t("model-status.switch", { name: suggestionName })}
          </Button>
        )}
        <Button
          size={`default-xs`}
          variant={`outline`}
          className={`h-6`}
          onClick={() => dispatch(setModel(AUTO_MODEL))}
        >
          {t("model-status.switch-auto")}
        </Button>
        <Button
          variant={`ghost`}
          size={`icon-xs`}
          className={`h-6 w-6`}
          onClick={() => setClosed([...closed, model])}
        >
          <X className={`h-3.5 w-3.5`} />
        </Button>
      </div>
    </div>
  );
}

export default ModelStatusNotice;
