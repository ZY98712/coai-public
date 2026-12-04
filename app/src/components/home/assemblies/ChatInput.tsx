import React, { useLayoutEffect } from "react";
import { setMemory } from "@/utils/memory.ts";
import { useTranslation } from "react-i18next";
import { FlexibleTextarea } from "@/components/ui/textarea.tsx";
import { useSelector } from "react-redux";
import { senderSelector } from "@/store/settings.ts";
import { blobEvent } from "@/events/blob.ts";
import { cn } from "@/components/ui/lib/utils.ts";
import { isEnter, withCtrl, withShift } from "@/utils/base.ts";
import { useMobile } from "@/utils/device.ts";
import { selectModel } from "@/store/chat.ts";
import { isImageModel } from "@/conf/generation.ts";
import { isVideoModel } from "@/conf/video.ts";

type ChatInputProps = {
  className?: string;
  target?: React.RefObject<HTMLTextAreaElement>;
  value: string;
  onValueChange: (value: string) => void;
  onEnterPressed: () => void;
  // compact: one line that grows (the phone's chat input)
  compact?: boolean;
};

function ChatInput({
  className,
  target,
  value,
  onValueChange,
  onEnterPressed,
  compact,
}: ChatInputProps) {
  const { t } = useTranslation();
  const sender = useSelector(senderSelector);
  const model = useSelector(selectModel);
  const placeholder = isImageModel(model)
    ? t("generation.placeholder-image")
    : isVideoModel(model)
    ? t("generation.placeholder-video")
    : t("chat.placeholder");

  const mobile = useMobile();

  // compact: grow with the text (wrapped lines too), up to about 6 lines
  useLayoutEffect(() => {
    const el = target?.current;
    if (!compact || !el) return;
    el.style.height = "auto";
    el.style.height = `${Math.min(el.scrollHeight, 168)}px`;
  }, [value, compact]);

  const rows = compact ? 1 : mobile ? 3 : 5;
  const maxRows = compact ? 6 : mobile ? 10 : 15;

  return (
    <FlexibleTextarea
      id={`input`}
      className={cn(
        "input-box thin-scrollbar",
        !compact && "min-h-[60px]",
        className,
      )}
      ref={target}
      value={value}
      rows={rows}
      minRows={rows}
      maxRows={maxRows}
      tight={compact}
      onChange={(e) => {
        onValueChange(e.target.value);
        setMemory("history", e.target.value);
      }}
      placeholder={placeholder}
      onKeyDown={async (e) => {
        if (isEnter(e)) {
          if (sender) {
            // on Enter, clear the input
            // on Ctrl + Enter or Shift + Enter, keep the input

            if (!withCtrl(e) && !withShift(e)) {
              e.preventDefault();
              onEnterPressed();
            } else {
              // add Enter to the input
              e.preventDefault();

              if (!target || !target.current) return;
              const input = target.current as HTMLTextAreaElement;
              const value = input.value;
              const selectionStart = input.selectionStart;
              const selectionEnd = input.selectionEnd;
              input.value =
                value.slice(0, selectionStart) +
                "\n" +
                value.slice(selectionEnd);
              input.selectionStart = input.selectionEnd = selectionStart + 1;
              onValueChange(input.value);
            }
          } else {
            // on Enter, keep the input & on Ctrl + Enter, send the input
            if (withCtrl(e)) {
              e.preventDefault();
              onEnterPressed();
            }
          }
        }
      }}
      // on transfer file
      onPaste={(e) => {
        const items = e.clipboardData.items;
        for (let i = 0; i < items.length; i++) {
          const item = items[i];
          if (item.kind === "file") {
            const file = item.getAsFile();
            file && blobEvent.emit(file);
          }
        }
      }}
    />
  );
}

export default ChatInput;
