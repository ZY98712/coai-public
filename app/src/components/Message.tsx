import { Message, UserRole } from "@/api/types.tsx";
import Markdown from "@/components/Markdown.tsx";
import {
  CalendarCheck2,
  CircleSlash,
  Cloud,
  CloudCog,
  Snowflake,
  Copy,
  File,
  Loader2,
  SquareMousePointer,
  PencilLine,
  Power,
  RotateCcw,
  Trash,
  Volume2,
  VolumeX,
} from "lucide-react";
import { canSpeak, isSpeaking, speak, stopSpeaking } from "@/utils/speech.ts";
import { toast } from "sonner";
import { filterMessage } from "@/utils/processor.ts";
import { copyClipboard, isContainDom, saveAsFile } from "@/utils/dom.ts";
import { useTranslation } from "react-i18next";
import { selectModel, selectSupportModels, useWorking } from "@/store/chat.ts";
import React, { Ref, useMemo, useRef, useState } from "react";
import { useModelStatus } from "@/api/model-status.ts";
import {
  answeredModel,
  parseAutoLine,
  pickSwitchModels,
} from "@/utils/switch-model.ts";
import { formatTurnYuan } from "@/utils/money.ts";
import { inputEvent } from "@/events/input.ts";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu.tsx";
import { cn } from "@/components/ui/lib/utils.ts";
import EditorProvider from "@/components/EditorProvider.tsx";
import Avatar from "@/components/Avatar.tsx";
import { useSelector } from "react-redux";
import { selectUsername } from "@/store/auth.ts";
import { appLogo } from "@/conf/env.ts";
import { motion } from "framer-motion";
import { ThinkContent } from "@/components/ThinkContent";

type MessageProps = {
  index: number;
  message: Message;
  end?: boolean;
  username?: string;
  onEvent?: (event: string, index?: number, message?: string) => void;
  ref?: Ref<HTMLElement>;
  sharing?: boolean;

  selected?: boolean;
  onFocus?: (event: React.MouseEvent<HTMLDivElement, MouseEvent>) => void;
  onFocusLeave?: (event: React.MouseEvent<HTMLDivElement, MouseEvent>) => void;
};

function MessageSegment(props: MessageProps) {
  const ref = useRef(null);
  const { message } = props;

  return (
    <div
      className={`message ${message.role}`}
      ref={ref}
      onClick={props.onFocus}
      onMouseEnter={props.onFocus}
      onMouseLeave={(event) => {
        try {
          if (isContainDom(ref.current, event.relatedTarget as HTMLElement))
            return;
          props.onFocusLeave && props.onFocusLeave(event);
        } catch (e) {
          console.debug(`[message] cannot leave focus: ${e}`);
        }
      }}
    >
      <MessageContent {...props} />
      <MessageQuota message={message} />
    </div>
  );
}

type MessageQuotaProps = {
  message: Message;
};

function MessageQuota({ message }: MessageQuotaProps) {
  const { t } = useTranslation();
  const [detail, setDetail] = useState(false);

  if (message.role === UserRole) return null;

  const frozen = message.frozen ?? 0;
  const quota = message.quota ?? 0;
  // While the reply is generated, show the points held for it; once it
  // ends, show what was actually charged (the rest of the hold is returned).
  const holding = !message.end && frozen > 0;
  if (!holding && quota <= 0) return null;

  const tip = holding
    ? t("quota-badge.frozen-tip")
    : frozen > 0
    ? t("quota-badge.charged-tip", {
        frozen: frozen.toFixed(2),
        refund: Math.max(frozen - quota, 0).toFixed(2),
      })
    : t("quota-badge.charged-tip-plain");
  const value = holding ? frozen : quota;

  return (
    <motion.div
      className={cn(
        "message-quota",
        message.plan && "subscription",
        holding && "opacity-80",
      )}
      title={tip}
      onClick={() => setDetail(!detail)}
      initial={{ opacity: 0, scale: 0.8 }}
      animate={{ opacity: 1, scale: 1 }}
      transition={{ duration: 0.3, ease: "easeOut" }}
      whileHover={{ scale: 1.05 }}
      whileTap={{ scale: 0.95 }}
    >
      <motion.div
        initial={{ rotate: 0 }}
        animate={{ rotate: detail ? 360 : 0 }}
        transition={{ duration: 0.5, ease: "easeInOut" }}
      >
        {message.plan ? (
          <CalendarCheck2 className={`h-4 w-4 icon`} />
        ) : holding ? (
          <Snowflake className={`h-4 w-4 icon`} />
        ) : detail ? (
          <CloudCog className={`h-4 w-4 icon`} />
        ) : (
          <Cloud className={`h-4 w-4 icon`} />
        )}
      </motion.div>
      <motion.span
        className={`quota`}
        initial={{ y: 10, opacity: 0 }}
        animate={{ y: 0, opacity: 1 }}
        transition={{ delay: 0.2, duration: 0.3 }}
      >
        {holding ? t("quota-badge.frozen") : t("quota-badge.charged")}{" "}
        {(value < 0 ? 0 : value).toFixed(detail ? 6 : 2)}
        {detail && !holding && frozen > 0 && (
          <span className={`ml-1 opacity-70`}>
            {t("quota-badge.detail", {
              frozen: frozen.toFixed(2),
              refund: Math.max(frozen - quota, 0).toFixed(2),
            })}
          </span>
        )}
      </motion.span>
    </motion.div>
  );
}

// Read aloud and copy, right under each finished answer (they used to be
// only in the message menu, which many people never found).
function MessageQuickActions({ content }: { content: string }) {
  const { t } = useTranslation();
  const [speaking, setSpeaking] = useState(false);
  const reading = speaking && isSpeaking(content);

  return (
    <div className={`message-quick`}>
      {canSpeak() && (
        <button
          className={cn("message-quick-btn", reading && "active")}
          onClick={() => {
            if (reading) {
              stopSpeaking();
              setSpeaking(false);
              return;
            }
            if (speak(content, () => setSpeaking(false))) setSpeaking(true);
            else toast.info(t("message.speak-empty"));
          }}
        >
          {reading ? (
            <VolumeX className={`h-3.5 w-3.5`} />
          ) : (
            <Volume2 className={`h-3.5 w-3.5`} />
          )}
          <span>{reading ? t("message.speak-stop") : t("message.speak")}</span>
        </button>
      )}
      <button
        className={`message-quick-btn`}
        onClick={async () => {
          await copyClipboard(filterMessage(content));
          toast.success(t("copied.success"));
        }}
      >
        <Copy className={`h-3.5 w-3.5`} />
        <span>{t("copied.prompt")}</span>
      </button>
    </div>
  );
}

// RetryBox: the frame of the buttons offered under a failed answer
function RetryBox({
  tip,
  note,
  children,
}: {
  tip: string;
  note: string;
  children: React.ReactNode;
}) {
  return (
    <div className={`message-switch`}>
      <p className={`message-switch-tip`}>{tip}</p>
      <div className={`message-switch-row`}>{children}</div>
      <p className={`message-switch-note`}>{note}</p>
    </div>
  );
}

// 19.65: a Claude answer that failed on the provider's side (not charged)
// gets one-click buttons to answer the same message with a GPT or a Gemini
// model, charged at that model's price; the selected model stays for the
// next messages.
function SwitchModelActions({
  content,
  onEvent,
}: {
  content: string;
  onEvent?: (event: string, index?: number, message?: string) => void;
}) {
  const { t } = useTranslation();
  const models = useSelector(selectSupportModels);
  const selected = useSelector(selectModel);
  const status = useModelStatus();
  const failed = answeredModel(content, selected);
  const choices = useMemo(
    () => pickSwitchModels(failed, models, status),
    [failed, models, status],
  );
  if (choices.length === 0) return null;

  return (
    <RetryBox tip={t("switch.tip")} note={t("switch.note")}>
      {choices.map((choice) => (
        <button
          key={choice.model.id}
          className={`message-switch-btn`}
          onClick={() =>
            onEvent && onEvent("switch", undefined, choice.model.id)
          }
        >
          <RotateCcw className={`h-3.5 w-3.5`} />
          <span>{t("switch.button", { model: choice.model.name })}</span>
          {choice.yuan > 0 && (
            <span className={`message-switch-price`}>
              {t("switch.price", { price: formatTurnYuan(choice.yuan) })}
            </span>
          )}
        </button>
      ))}
    </RetryBox>
  );
}

// 19.66: a video that failed after the provider had started it is not made
// again automatically (each attempt may be paid); the user decides.
function RegenerateVideoActions({
  onEvent,
}: {
  onEvent?: (event: string, index?: number, message?: string) => void;
}) {
  const { t } = useTranslation();
  return (
    <RetryBox tip={t("regenerate.tip")} note={t("regenerate.note")}>
      <button
        className={`message-switch-btn`}
        onClick={() => onEvent && onEvent("restart")}
      >
        <RotateCcw className={`h-3.5 w-3.5`} />
        <span>{t("regenerate.button")}</span>
      </button>
    </RetryBox>
  );
}

type MessageMenuProps = {
  children?: React.ReactNode;
  message: Message;
  end?: boolean;
  index: number;
  onEvent?: (event: string, index?: number, message?: string) => void;
  setEditedMessage: (message: string) => void;
  setOpen: (open: boolean) => void;
  align?: "start" | "end";
};

function MessageMenu({
  children,
  align,
  message,
  end,
  index,
  onEvent,
  setEditedMessage,
  setOpen,
}: MessageMenuProps) {
  const { t } = useTranslation();
  const isAssistant = message.role === "assistant";
  const notInOutput = message.end !== false;
  // while an answer is being written, the conversation is not changed:
  // the server would apply the edit or removal to a different message
  const working = useWorking();
  const disableDelete = working || (isAssistant && end && !notInOutput);
  const [dropdown, setDropdown] = useState(false);

  return (
    <DropdownMenu open={dropdown} onOpenChange={setDropdown}>
      <DropdownMenuTrigger className={cn(`flex flex-row outline-none`)}>
        {children}
      </DropdownMenuTrigger>
      <DropdownMenuContent align={align}>
        {isAssistant && end ? (
          <DropdownMenuItem
            disabled={working && notInOutput}
            onClick={() => {
              onEvent && onEvent(message.end !== false ? "restart" : "stop");
              setDropdown(false);
            }}
          >
            {notInOutput ? (
              <>
                <RotateCcw className={`h-4 w-4 mr-1.5`} />
                {t("message.restart")}
              </>
            ) : (
              <>
                <Power className={`h-4 w-4 mr-1.5`} />
                {t("message.stop")}
              </>
            )}
          </DropdownMenuItem>
        ) : null}
        {canSpeak() && message.content.length > 0 && (
          <DropdownMenuItem
            onClick={() => {
              if (isSpeaking(message.content)) {
                stopSpeaking();
                return;
              }
              if (!speak(message.content)) toast.info(t("message.speak-empty"));
            }}
          >
            {isSpeaking(message.content) ? (
              <>
                <VolumeX className={`h-4 w-4 mr-1.5`} />
                {t("message.speak-stop")}
              </>
            ) : (
              <>
                <Volume2 className={`h-4 w-4 mr-1.5`} />
                {t("message.speak")}
              </>
            )}
          </DropdownMenuItem>
        )}
        <DropdownMenuItem
          onClick={() => copyClipboard(filterMessage(message.content))}
        >
          <Copy className={`h-4 w-4 mr-1.5`} />
          {t("message.copy")}
        </DropdownMenuItem>
        <DropdownMenuItem
          onClick={() => {
            // through ChatWrapper's state: setting the controlled textarea's
            // value directly left the state empty (could not be sent)
            inputEvent.emit(filterMessage(message.content));
            document.getElementById("input")?.focus();
          }}
        >
          <SquareMousePointer className={`h-4 w-4 mr-1.5`} />
          {t("message.use")}
        </DropdownMenuItem>
        <DropdownMenuItem
          disabled={disableDelete}
          onClick={() => {
            // always the message as it is now (after a restart the answer
            // is a new one)
            setEditedMessage(message.content);
            setOpen(true);
          }}
        >
          <PencilLine className={`h-4 w-4 mr-1.5`} />
          {t("message.edit")}
        </DropdownMenuItem>
        <DropdownMenuItem
          disabled={disableDelete}
          onClick={() => onEvent && onEvent("remove", index)}
        >
          <Trash className={`h-4 w-4 mr-1.5`} />
          {t("message.remove")}
        </DropdownMenuItem>
        <DropdownMenuItem
          onClick={() =>
            saveAsFile(
              `message-${message.role}.txt`,
              filterMessage(message.content),
            )
          }
        >
          <File className={`h-4 w-4 mr-1.5`} />
          {t("message.save")}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function MessageContent({
  message,
  end,
  index,
  onEvent,
  selected,
  username,
}: MessageProps) {
  const isUser = message.role === "user";
  const hasContent = message.content.length > 0;
  const isAssistant = message.role === "assistant";
  const isOutput = message.end === false;
  const user = useSelector(selectUsername);
  const { t } = useTranslation();

  const [open, setOpen] = useState(false);
  const [editedMessage, setEditedMessage] = useState<string | undefined>("");

  // parse think content
  const parseThinkContent = (content: string) => {
    // check if there is a start tag

    const startMatch = content.match(/<think>\n?(.*?)(?:<\/think>|$)/s);
    if (startMatch) {
      const thinkContent = startMatch[1];
      // if there is an end tag, remove the whole matching part;
      // if not, keep the remaining content
      const hasEndTag = content.includes("</think>");
      const restContent = hasEndTag
        ? content.replace(startMatch[0], "").trim()
        : content.substring(content.indexOf("<think>") + 7).trim();

      return {
        thinkContent,
        restContent: hasEndTag ? restContent : "",
        isComplete: hasEndTag,
      };
    }
    return null;
  };

  // "自动选模型": the first line names the model that answered
  const autoLine = isAssistant ? parseAutoLine(message.content) : null;
  const body = autoLine ? autoLine.body : message.content;
  const parsedContent = body.length ? parseThinkContent(body) : null;

  return (
    <div className={"content-wrapper"}>
      <EditorProvider
        submittable={true}
        onSubmit={(value) => onEvent && onEvent("edit", index, value)}
        open={open}
        setOpen={setOpen}
        value={editedMessage ?? ""}
        onChange={setEditedMessage}
      />
      <div className={`message-avatar-wrapper`}>
        {!selected ? (
          isUser ? (
            <Avatar
              className={`message-avatar animate-fade-in`}
              username={username ?? user}
            />
          ) : (
            <img
              src={appLogo}
              alt={``}
              className={`message-avatar animate-fade-in`}
            />
          )
        ) : (
          <MessageMenu
            message={message}
            end={end}
            index={index}
            onEvent={onEvent}
            setEditedMessage={setEditedMessage}
            setOpen={setOpen}
            align={isUser ? "end" : "start"}
          >
            <div
              className={`message-avatar flex flex-row items-center justify-center cursor-pointer select-none opacity-0 animate-fade-in`}
            >
              <PencilLine className={`h-4 w-4`} />
            </div>
          </MessageMenu>
        )}
      </div>
      <div className={`relative message-content`}>
        {autoLine && (
          <div className={`auto-chip`}>
            {t("auto.chip", { kind: autoLine.kind, model: autoLine.model })}
          </div>
        )}
        {hasContent ? (
          <>
            {parsedContent ? (
              <>
                <ThinkContent
                  content={parsedContent.thinkContent}
                  isComplete={parsedContent.isComplete}
                />
                {parsedContent.restContent && (
                  <Markdown
                    loading={message.end === false}
                    children={parsedContent.restContent}
                    acceptHtml={false}
                  />
                )}
              </>
            ) : (
              <Markdown
                loading={message.end === false}
                children={body}
                acceptHtml={false}
              />
            )}
          </>
        ) : message.end === true ? (
          <CircleSlash className={`h-5 w-5 m-1`} />
        ) : (
          <Loader2 className={`h-5 w-5 m-1 animate-spin`} />
        )}

        {isAssistant && hasContent && isOutput && (
          <Loader2
            className={`absolute right-0 bottom-0 h-3.5 w-3.5 m-1 animate-spin`}
          />
        )}
        {isAssistant && hasContent && !isOutput && (
          <MessageQuickActions content={message.content} />
        )}
        {isAssistant && message.retry && end && !isOutput && (
          <SwitchModelActions content={message.content} onEvent={onEvent} />
        )}
        {isAssistant && message.regenerate && end && !isOutput && (
          <RegenerateVideoActions onEvent={onEvent} />
        )}
      </div>
    </div>
  );
}

export default MessageSegment;
