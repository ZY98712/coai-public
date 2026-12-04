import { useState } from "react";
import { useDispatch, useSelector } from "react-redux";
import { useTranslation } from "react-i18next";
import { Lightbulb, X } from "lucide-react";
import {
  contextSelector,
  historySelector,
  longTipSelector,
  setLongTip,
  slimSelector,
} from "@/store/settings.ts";
import {
  selectCurrent,
  useConversationActions,
  useMessages,
} from "@/store/chat.ts";
import { Button } from "@/components/ui/button.tsx";

// About how many characters of earlier messages each new message carries
// before the tip shows (roughly 10,000 - 15,000 tokens).
const longChatChars = 15000;
const slimKeep = 2; // same as the server's saving mode
const slimChars = 800;

// carriedChars estimates how much of the conversation the next message
// sends along: the last `window` messages, old long answers cut when saving
// mode is on.
function carriedChars(
  messages: { role: string; content: string }[],
  window: number,
  slim: boolean,
): number {
  const recent = messages.slice(-Math.max(1, window));
  let answers = 0;
  let total = 0;
  for (let i = recent.length - 1; i >= 0; i--) {
    const m = recent[i];
    let size = m.content.length;
    if (m.role === "assistant") {
      answers++;
      if (slim && answers > slimKeep) size = Math.min(size, slimChars);
    }
    total += size;
  }
  return total;
}

// LongChatNotice suggests a new conversation once a chat carries a lot of
// earlier text with every message. Closing hides it for this conversation;
// "don't show again" turns it off in the settings.
function LongChatNotice() {
  const { t } = useTranslation();
  const dispatch = useDispatch();
  const enabled = useSelector(longTipSelector);
  const context = useSelector(contextSelector);
  const history = useSelector(historySelector);
  const slim = useSelector(slimSelector);
  const current = useSelector(selectCurrent);
  const messages = useMessages();
  const { toggle } = useConversationActions();
  const [closed, setClosed] = useState<number[]>([]);

  if (!enabled || !context || closed.includes(current)) return null;
  const chars = carriedChars(messages, history, slim);
  if (chars < longChatChars) return null;

  return (
    <div
      className={`flex flex-row flex-wrap items-center gap-x-2 gap-y-1.5 rounded-md border border-sky-500/40 bg-sky-500/10 px-3 py-1.5 text-xs text-sky-900 dark:text-sky-100`}
    >
      <Lightbulb className={`h-3.5 w-3.5 shrink-0`} />
      <span className={`flex-1 min-w-[12rem]`}>
        {t("long-chat.notice", { chars: Math.round(chars / 1000) })}
      </span>
      <div className={`flex flex-row gap-1.5`}>
        <Button
          size={`default-xs`}
          className={`h-6`}
          onClick={() => toggle(-1)}
        >
          {t("long-chat.new")}
        </Button>
        <Button
          size={`default-xs`}
          variant={`outline`}
          className={`h-6`}
          onClick={() => dispatch(setLongTip(false))}
        >
          {t("long-chat.never")}
        </Button>
        <Button
          size={`icon-xs`}
          variant={`ghost`}
          className={`h-6 w-6`}
          onClick={() => setClosed([...closed, current])}
          aria-label={t("close")}
        >
          <X className={`h-3.5 w-3.5`} />
        </Button>
      </div>
    </div>
  );
}

export default LongChatNotice;
