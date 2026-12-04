import { useTranslation } from "react-i18next";
import { useDispatch, useSelector } from "react-redux";
import { Brain } from "lucide-react";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover.tsx";
import { ChatAction } from "@/components/home/assemblies/ChatAction.tsx";
import { cn } from "@/components/ui/lib/utils.ts";
import { effortLevels, effortSelector, setEffort } from "@/store/settings.ts";

// Thinking strength in the computer's chat input bar (also in the settings
// and, on phones, in the + panel): how long GPT, Gemini and Claude think before
// answering. "Saving" thinks less (cheaper, and less likely to use up the
// reply length thinking); "deep" thinks more.
export default function EffortAction() {
  const { t } = useTranslation();
  const dispatch = useDispatch();
  const effort = useSelector(effortSelector);

  return (
    <Popover>
      <PopoverTrigger asChild>
        <div>
          <ChatAction
            active={effort !== "standard"}
            text={`${t("settings.effort")}：${t(`settings.effort-${effort}`)}`}
          >
            <Brain className={`h-4 w-4`} />
          </ChatAction>
        </div>
      </PopoverTrigger>
      <PopoverContent className={`w-72 p-3`} side={`top`} align={`start`}>
        <div className={`flex flex-col gap-2`}>
          <div className={`text-sm font-medium`}>{t("settings.effort")}</div>
          <div className={`m-seg w-full`} role="radiogroup">
            {effortLevels.map((level) => (
              <button
                key={level}
                role="radio"
                aria-checked={effort === level}
                className={cn("m-seg-btn flex-1", effort === level && "active")}
                onClick={() => dispatch(setEffort(level))}
              >
                {t(`settings.effort-${level}`)}
              </button>
            ))}
          </div>
          <p className={`text-xs leading-relaxed text-muted-foreground`}>
            {t("settings.effort-tip")}
          </p>
        </div>
      </PopoverContent>
    </Popover>
  );
}
