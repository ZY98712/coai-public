import { useTranslation } from "react-i18next";
import React, { useEffect, useMemo, useReducer, useRef, useState } from "react";
import FileAction from "@/components/FileProvider.tsx";
import { useSelector } from "react-redux";
import { selectAuthenticated, selectInit } from "@/store/auth.ts";
import {
  listenMessageEvent,
  selectCurrent,
  selectModel,
  selectSupportModels,
  useMessageActions,
  useMessages,
  useWorking,
} from "@/store/chat.ts";
import { formatMessage, nativeFiles } from "@/utils/processor.ts";
import ChatInterface from "@/components/home/ChatInterface.tsx";
import { clearHistoryState, getQueryParam } from "@/utils/path.ts";
import { forgetMemory, popMemory } from "@/utils/memory.ts";
import {
  alignSelector,
  sensitiveCheckSelector,
  voiceChatSelector,
} from "@/store/settings.ts";
import {
  findSensitive,
  hasSensitive,
  SensitiveFound,
} from "@/utils/sensitive.ts";
import SensitiveDialog from "@/components/home/SensitiveDialog.tsx";
import { speak, stopSpeaking } from "@/utils/speech.ts";
import { inVoiceCall } from "@/utils/voicecall.ts";
import { FileArray } from "@/api/file.ts";
import {
  NewConversationAction,
  WebAction,
  IncognitoAction,
  IncognitoNotice,
} from "@/components/home/assemblies/ChatAction.tsx";
import ChatSpace from "@/components/home/ChatSpace.tsx";
import ActionButton, {
  ActionCommand,
} from "@/components/home/assemblies/ActionButton.tsx";
import ChatInput from "@/components/home/assemblies/ChatInput.tsx";
import VideoOptions from "@/components/home/assemblies/VideoOptions.tsx";
import GenerationNotice from "@/components/home/assemblies/GenerationNotice.tsx";
import TopUpNotice from "@/components/home/assemblies/TopUpNotice.tsx";
import PlanExpiryNotice from "@/components/home/assemblies/PlanExpiryNotice.tsx";
import ModelStatusNotice from "@/components/home/assemblies/ModelStatusNotice.tsx";
import LongChatNotice from "@/components/home/assemblies/LongChatNotice.tsx";
import ScrollAction from "@/components/home/assemblies/ScrollAction.tsx";
import { cn } from "@/components/ui/lib/utils.ts";
import { goAuth } from "@/utils/app.ts";
import { AUTO_MODEL, getModelFromId } from "@/conf/model.ts";
import { ModelArea } from "@/components/home/ModelArea.tsx";
import { toast } from "sonner";
import { VoiceAction } from "@/components/VoiceProvider.tsx";
import { KnowledgeAction } from "@/components/home/KnowledgeManager.tsx";
import FileChips from "@/components/home/assemblies/FileChips.tsx";
import { blobEvent } from "@/events/blob.ts";
import { inputEvent } from "@/events/input.ts";
import { Upload } from "lucide-react";
import { motion } from "framer-motion";
import { useMobile } from "@/utils/device.ts";
import MobileComposer from "@/components/home/MobileComposer.tsx";
import EffortAction from "@/components/home/assemblies/EffortAction.tsx";
import RealtimeDialog from "@/components/home/RealtimeDialog.tsx";
import { ChatAction } from "@/components/home/assemblies/ChatAction.tsx";
import { AudioLines } from "lucide-react";
import PriceNotice from "@/components/home/assemblies/PriceNotice.tsx";

type InterfaceProps = {
  scrollable: boolean;
  setTarget: (instance: HTMLElement | null) => void;
};

function Interface(props: InterfaceProps) {
  const messages = useMessages();
  return messages.length > 0 ? <ChatInterface {...props} /> : <ChatSpace />;
}

function fileReducer(state: FileArray, action: Record<string, any>): FileArray {
  switch (action.type) {
    case "add":
      return [...state, action.payload];
    case "remove":
      return state.filter((_, i) => i !== action.payload);
    case "clear":
      return [];
    default:
      return state;
  }
}

function ChatWrapper() {
  const { t } = useTranslation();
  const { send: sendAction } = useMessageActions();
  const process = listenMessageEvent();
  const [files, fileDispatch] = useReducer(fileReducer, []);
  const [input, setInput] = useState("");
  const [visible, setVisibility] = useState(false);
  const init = useSelector(selectInit);
  const current = useSelector(selectCurrent);
  const auth = useSelector(selectAuthenticated);
  const model = useSelector(selectModel);
  const target = useRef(null);
  const align = useSelector(alignSelector);
  const sensitiveCheck = useSelector(sensitiveCheckSelector);
  const [sensitive, setSensitive] = useState<SensitiveFound | null>(null);

  const working = useWorking();
  const mobile = useMobile();
  const [calling, setCalling] = useState(false);
  const messages = useMessages();
  const voiceChat = useSelector(voiceChatSelector);
  // the reply being written, read aloud when finished (voice conversation);
  // with its conversation, so another conversation's message at the same
  // place is not read
  const streaming = useRef<{ id: number; index: number } | null>(null);
  const supportModels = useSelector(selectSupportModels);

  const requireAuth = useMemo(
    (): boolean =>
      model === AUTO_MODEL || !!getModelFromId(supportModels, model)?.auth,
    [model, supportModels],
  );

  const [instance, setInstance] = useState<HTMLElement | null>(null);

  // drag files anywhere on the chat to upload them
  const [dragging, setDragging] = useState(false);
  const dragDepth = useRef(0);
  const hasFiles = (e: React.DragEvent) =>
    Array.from(e.dataTransfer?.types || []).includes("Files");

  function clearFile() {
    fileDispatch({ type: "clear" });
  }

  async function processSend(
    data: string,
    passAuth?: boolean,
    voice?: boolean,
  ): Promise<boolean> {
    if (requireAuth && !auth && !passAuth) {
      toast(t("login-require"), {
        description: t("login-require-prompt"),
        action: {
          label: t("login"),
          onClick: goAuth,
        },
      });
      return false;
    }

    if (working) return false;

    const message: string = formatMessage(files, data);
    // a photo or file alone can be sent without typing anything
    if (message.length > 0 && (data.trim().length > 0 || files.length > 0)) {
      if (await sendAction(message, undefined, nativeFiles(files), { voice })) {
        forgetMemory("history");
        clearFile();
        return true;
      }
    }
    return false;
  }

  // what was said: sent at once in voice conversation, otherwise added to
  // the input to check first
  async function handleVoiceText(text: string): Promise<boolean> {
    if (voiceChat && !working) {
      stopSpeaking();
      if (await processSend(text, false, true)) {
        setInput("");
        return true;
      }
    }
    setInput((prev) =>
      prev.trim().length > 0 ? `${prev.trimEnd()} ${text}` : text,
    );
    return false;
  }
  // the recorder calls back when the speech is turned into text, with the
  // handler of the render that started recording: go through a ref so the
  // files, model and conversation of now are used
  const voiceTextRef = useRef(handleVoiceText);
  voiceTextRef.current = handleVoiceText;
  const onVoiceText = (text: string) => voiceTextRef.current(text);
  // the "发送" button on the voice notice sends the input as it is then
  const sendRef = useRef(handleSend);
  sendRef.current = handleSend;

  // voice conversation: read each new answer aloud when it is finished
  useEffect(() => {
    const index = messages.length - 1;
    const last = messages[index];
    if (!last || last.role !== "assistant") return;
    if (last.end === false) {
      streaming.current = { id: current, index };
      return;
    }
    const pending = streaming.current;
    if (pending && pending.id === current && pending.index === index) {
      streaming.current = null;
      // (not during a Claude voice call, which reads the answer itself)
      if (voiceChat && !inVoiceCall() && last.content.trim().length > 0)
        speak(last.content);
    }
  }, [messages, voiceChat, current]);

  async function handleSend(skipCheck?: boolean) {
    // ID card, phone or bank card numbers: ask first (privacy, 19.58)
    if (!skipCheck && sensitiveCheck && !working) {
      const found = findSensitive(input);
      if (hasSensitive(found)) {
        setSensitive(found);
        return;
      }
    }
    // because of the function wrapper, we need to update the selector state using props.
    if (await processSend(input)) {
      setInput("");
    }
  }

  async function handleCancel() {
    process({ id: current, event: "stop" });
  }

  // "use this message" in a message's menu puts it in the input box
  useEffect(() => {
    const fill = (text: string) => setInput(text);
    inputEvent.addEventListener(fill);
    return () => inputEvent.removeEventListener(fill);
  }, []);

  useEffect(() => {
    window.addEventListener("load", () => {
      const el = document.getElementById("input");
      if (el) el.focus();
    });
  }, []);

  useEffect(() => {
    if (!init) return;
    // A link with ?q= puts the words in the box; the user decides whether
    // to send them (a link someone else made must not spend points).
    const query = getQueryParam("q").trim();
    if (query.length > 0) {
      setInput(query);
      document.getElementById("input")?.focus();
    }
    clearHistoryState();
  }, [init]);

  useEffect(() => {
    const history: string = popMemory("history");
    if (history.length) {
      setInput(history);
      toast(t("chat.recall"), {
        description: t("chat.recall-desc"),
        action: {
          label: t("chat.recall-cancel"),
          onClick: () => {
            setInput("");
          },
        },
      });
    }
  }, []);

  return (
    <div
      className={`chat-container relative bg-background`}
      onDragEnter={(e) => {
        if (!hasFiles(e)) return;
        e.preventDefault();
        dragDepth.current += 1;
        setDragging(true);
      }}
      onDragOver={(e) => {
        if (!hasFiles(e)) return;
        e.preventDefault();
        e.dataTransfer.dropEffect = "copy";
      }}
      onDragLeave={(e) => {
        if (!hasFiles(e)) return;
        dragDepth.current = Math.max(0, dragDepth.current - 1);
        if (dragDepth.current === 0) setDragging(false);
      }}
      onDrop={(e) => {
        if (!hasFiles(e)) return;
        e.preventDefault();
        e.stopPropagation();
        dragDepth.current = 0;
        setDragging(false);
        const dropped = Array.from(e.dataTransfer.files || []);
        if (dropped.length > 0) blobEvent.emit(dropped);
      }}
    >
      {dragging && (
        <div
          className={`pointer-events-none absolute inset-2 z-50 flex flex-col items-center justify-center gap-2 rounded-xl border-2 border-dashed border-primary bg-background/95 backdrop-blur-sm text-center`}
        >
          <Upload className={`h-8 w-8 text-primary`} />
          <p className={`text-base font-medium`}>{t("file.drop-here")}</p>
          <p className={`text-xs text-muted-foreground px-6`}>
            {t("file.drop-hint")}
          </p>
        </div>
      )}
      <div className={`chat-wrapper`}>
        <Interface setTarget={setInstance} scrollable={!visible} />
        <div className={`chat-input`}>
          <div className={`composer-notices`}>
            <ModelStatusNotice />
            <PriceNotice />
            <TopUpNotice />
            <PlanExpiryNotice />
            <LongChatNotice />
            <GenerationNotice />
            <IncognitoNotice />
            <VideoOptions />
          </div>
          {mobile ? (
            <>
              <div className={`m-scroll-down`}>
                <ScrollAction
                  visible={visible}
                  setVisibility={setVisibility}
                  target={instance}
                />
              </div>
              {/* uploads (camera, photos, files) still go through it */}
              <div className={`hidden`}>
                <FileAction files={files} dispatch={fileDispatch} />
              </div>
              <MobileComposer
                files={files}
                onRemoveFile={(index) =>
                  fileDispatch({ type: "remove", payload: index })
                }
                input={input}
                setInput={setInput}
                target={target}
                working={working}
                onSend={() => handleSend()}
                onCancel={handleCancel}
                onVoiceText={onVoiceText}
                onVoiceSend={() => sendRef.current()}
              />
            </>
          ) : (
            <motion.div
              className={`composer`}
              initial={{ opacity: 0, y: 16 }}
              animate={{ opacity: 1, y: 0 }}
              transition={{ duration: 0.35, ease: "easeOut" }}
            >
              <FileChips
                files={files}
                onRemove={(index) =>
                  fileDispatch({ type: "remove", payload: index })
                }
              />
              <div className={`relative w-full`}>
                <ChatInput
                  className={cn(
                    "rounded-none border-0 bg-transparent w-full",
                    align && "align",
                  )}
                  target={target}
                  value={input}
                  onValueChange={setInput}
                  onEnterPressed={() => handleSend()}
                />
              </div>
              <div className={`composer-bar`}>
                <ModelArea />
                <WebAction />
                <FileAction files={files} dispatch={fileDispatch} />
                <VoiceAction
                  onText={onVoiceText}
                  onSend={() => sendRef.current()}
                />
                <ChatAction
                  text={t("realtime.button")}
                  onClick={() => {
                    if (!auth) {
                      toast(t("login-require"), {
                        action: { label: t("login"), onClick: goAuth },
                      });
                      return;
                    }
                    setCalling(true);
                  }}
                >
                  <AudioLines className={`h-4 w-4`} />
                </ChatAction>
                <EffortAction />
                <KnowledgeAction />
                <IncognitoAction />
                <ScrollAction
                  visible={visible}
                  setVisibility={setVisibility}
                  target={instance}
                />
                <div className={`grow`} />
                <div className={`chat-action-new`}>
                  <NewConversationAction />
                </div>
                <div className={`action-command`}>
                  <ActionCommand input={input} />
                </div>
                <ActionButton
                  working={working}
                  onClick={() => (working ? handleCancel() : handleSend())}
                />
              </div>
            </motion.div>
          )}
          <p className={`composer-hint`}>{t("privacy.input-hint")}</p>
          <SensitiveDialog
            found={sensitive}
            onCancel={() => {
              setSensitive(null);
              document.getElementById("input")?.focus();
            }}
            onSend={() => {
              setSensitive(null);
              handleSend(true);
            }}
          />
          {!mobile && <RealtimeDialog open={calling} setOpen={setCalling} />}
        </div>
      </div>
    </div>
  );
}

export default ChatWrapper;
