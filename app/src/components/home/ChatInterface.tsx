import React, { useEffect } from "react";
import { Message } from "@/api/types.tsx";
import { useSelector } from "react-redux";
import {
  listenMessageEvent,
  selectCurrent,
  useMessages,
} from "@/store/chat.ts";
import MessageSegment from "@/components/Message.tsx";
import { ScrollArea } from "@/components/ui/scroll-area.tsx";
import { motion } from "framer-motion";
import { useTranslation } from "react-i18next";

type ChatInterfaceProps = {
  scrollable: boolean;
  setTarget: (target: HTMLDivElement | null) => void;
};

const shouldRenderMessage = (message: Message): boolean => {
  if (message.role === "tool") {
    return false;
  }

  if (message.role && message.role.startsWith("virtualRole::")) {
    return false;
  }

  return true;
};

// Opening a long conversation used to draw every message at once (Markdown,
// formulas, code blocks), which froze the page for a second or more on a
// slower computer or phone. Now the latest messages are drawn first and the
// older ones when the reader scrolls up to them (or taps "show earlier").
// Messages already in the conversation when it is opened appear without the
// entrance animation, which held every answer back by a quarter second.
const FirstBatch = 12;
const MoreBatch = 20;

type View = { id: number; base: number; shown: number };

function ChatInterface({ scrollable, setTarget }: ChatInterfaceProps) {
  const { t } = useTranslation();
  const ref = React.useRef<HTMLDivElement>(null);
  const top = React.useRef<HTMLDivElement>(null);
  const keep = React.useRef<number | null>(null);
  const messages: Message[] = useMessages();
  const process = listenMessageEvent();
  const current: number = useSelector(selectCurrent);
  const [selected, setSelected] = React.useState(-1);

  // base: messages present when the conversation was opened (no animation);
  // shown: how many of the latest messages are drawn
  const [view, setView] = React.useState<View>(() => ({
    id: current,
    base: current === -1 ? 0 : messages.length,
    shown: FirstBatch,
  }));
  // the first message drawn last time: a new chat that just got its number
  // still starts with it (opening another conversation does not)
  const first = React.useRef<Message | undefined>(messages[0]);
  useEffect(() => {
    first.current = messages[0];
  });
  let { base, shown } = view;
  if (view.id !== current) {
    const raised = view.id === -1 && first.current === messages[0];
    if (!raised) {
      base = messages.length;
      shown = FirstBatch;
    }
    setView({ id: current, base, shown });
  }

  const renderableMessages = React.useMemo(
    () =>
      messages
        .map((message, index) => ({ message, index }))
        .filter(({ message }) => shouldRenderMessage(message)),
    [messages],
  );
  // only messages that were there when the conversation was opened are held
  // back; new ones (sent while it is open) are always drawn
  const older = renderableMessages.filter(({ index }) => index < base).length;
  const hidden = Math.max(0, older - shown);
  const visible =
    hidden > 0 ? renderableMessages.slice(hidden) : renderableMessages;

  const showEarlier = React.useCallback(() => {
    const el = ref.current;
    if (el) keep.current = el.scrollHeight - el.scrollTop;
    setView((v) => ({ ...v, shown: v.shown + MoreBatch }));
  }, []);

  useEffect(() => {
    if (!ref.current || !scrollable) return;
    const el = ref.current;
    el.scrollTop = el.scrollHeight;
  }, [renderableMessages, scrollable]);

  // another conversation opened: start at its latest message (even if the
  // previous one was scrolled up), before the earlier ones could be asked for
  React.useLayoutEffect(() => {
    const el = ref.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [view.id]);

  // older messages were added above: stay at the same place
  React.useLayoutEffect(() => {
    const el = ref.current;
    if (!el || keep.current === null) return;
    el.scrollTop = el.scrollHeight - keep.current;
    keep.current = null;
  }, [shown]);

  // scrolling up to the top draws the earlier messages
  useEffect(() => {
    const el = top.current;
    if (!el || hidden === 0 || typeof IntersectionObserver === "undefined")
      return;
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((e) => e.isIntersecting)) showEarlier();
      },
      { root: ref.current, rootMargin: "400px 0px 0px 0px" },
    );
    observer.observe(el);
    return () => observer.disconnect();
  }, [hidden, showEarlier, current]);

  useEffect(() => {
    setTarget(ref.current);
  }, [ref, setTarget]);

  return (
    <ScrollArea className="chat-content" ref={ref}>
      <div className="chat-messages-wrapper">
        {hidden > 0 && (
          <div ref={top} className={`flex justify-center py-2`}>
            <button
              className={`rounded-full border px-3 py-1 text-xs text-muted-foreground hover:bg-muted`}
              onClick={showEarlier}
            >
              {t("conversation.show-earlier", { count: hidden })}
            </button>
          </div>
        )}
        {visible.map(({ message, index: originalIndex }) => (
          <motion.div
            key={`message-${originalIndex}`}
            initial={originalIndex < base ? false : { opacity: 0, y: 20 }}
            animate={{ opacity: 1, y: 0 }}
            transition={{
              type: "spring",
              stiffness: 500,
              damping: 30,
              mass: 1,
              delay:
                message.role === "assistant" || message.role === "system"
                  ? 0.25
                  : 0,
            }}
          >
            <MessageSegment
              message={message}
              end={originalIndex === messages.length - 1}
              onEvent={(event: string, index?: number, message?: string) => {
                process({
                  id: current,
                  event,
                  index: index ?? originalIndex,
                  message,
                });
              }}
              index={originalIndex}
              selected={selected === originalIndex}
              onFocus={() => setSelected(originalIndex)}
              onFocusLeave={() => setSelected(-1)}
            />
          </motion.div>
        ))}
      </div>
    </ScrollArea>
  );
}

export default ChatInterface;
