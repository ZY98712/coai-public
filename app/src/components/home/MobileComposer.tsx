import React, { useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { useDispatch, useSelector } from "react-redux";
import { toast } from "sonner";
import {
  ArrowUp,
  BookOpen,
  Brain,
  Camera,
  FileText,
  Globe,
  ImageIcon,
  Mic,
  Paperclip,
  Phone,
  Plus,
  Square,
  X,
  EyeOff,
} from "lucide-react";
import { cn } from "@/components/ui/lib/utils.ts";
import { Switch } from "@/components/ui/switch.tsx";
import ChatInput from "@/components/home/assemblies/ChatInput.tsx";
import FileChips from "@/components/home/assemblies/FileChips.tsx";
import MobileSheet from "@/components/home/MobileSheet.tsx";
import MobileModelPicker from "@/components/home/MobileModelPicker.tsx";
import { KnowledgeDialog } from "@/components/home/KnowledgeManager.tsx";
import RealtimeDialog from "@/components/home/RealtimeDialog.tsx";
import { VoiceAction } from "@/components/VoiceProvider.tsx";
import { supportsNativePDF } from "@/components/FileProvider.tsx";
import { FileArray } from "@/api/file.ts";
import { blobEvent } from "@/events/blob.ts";
import {
  selectIncognito,
  selectModel,
  selectWeb,
  toggleWeb,
  useConversationActions,
} from "@/store/chat.ts";
import {
  knowledgeSelector,
  pdfNativeSelector,
  setKnowledge,
  setPdfNative,
  setVoiceChat,
  voiceChatSelector,
  effortSelector,
  effortLevels,
  setEffort,
} from "@/store/settings.ts";
import { selectAuthenticated } from "@/store/auth.ts";
import { goAuth } from "@/utils/app.ts";

// The phone's chat input, laid out like the ChatGPT and Claude apps:
// [+] [model] [message...] [send] (the model button since 19.82). The "+" (or a swipe up on the input) opens a
// panel with the camera, the photo library, files and the switches (web
// search, my knowledge base, original PDFs).

type MobileComposerProps = {
  files: FileArray;
  onRemoveFile: (index: number) => void;
  input: string;
  setInput: React.Dispatch<React.SetStateAction<string>>;
  target: React.RefObject<HTMLTextAreaElement>;
  working: boolean;
  onSend: () => void;
  onCancel: () => void;
  onVoiceText: (text: string) => Promise<boolean> | boolean;
  onVoiceSend: () => void;
};

const SwipeOpen = 36; // px swiped up on the input to open the panel

function pick(files: FileList | null) {
  const list = Array.from(files || []);
  if (list.length > 0) blobEvent.emit(list);
}

function MobileComposer({
  files,
  onRemoveFile,
  input,
  setInput,
  target,
  working,
  onSend,
  onCancel,
  onVoiceText,
  onVoiceSend,
}: MobileComposerProps) {
  const { t } = useTranslation();
  const dispatch = useDispatch();
  const auth = useSelector(selectAuthenticated);
  const model = useSelector(selectModel);
  const web = useSelector(selectWeb);
  const knowledge = useSelector(knowledgeSelector);
  const pdfNative = useSelector(pdfNativeSelector);
  const incognito = useSelector(selectIncognito);
  const { setIncognito } = useConversationActions();
  const voiceChat = useSelector(voiceChatSelector);
  const effort = useSelector(effortSelector);
  const [sheet, setSheet] = useState(false);
  const [manage, setManage] = useState(false);
  const [calling, setCalling] = useState(false);

  const camera = useRef<HTMLInputElement>(null);
  const photos = useRef<HTMLInputElement>(null);
  const anyFile = useRef<HTMLInputElement>(null);
  const swipe = useRef<{ x: number; y: number } | null>(null);

  const canSend = input.trim().length > 0 || files.length > 0;
  const pdfAllowed = supportsNativePDF(model);

  const open = (ref: React.RefObject<HTMLInputElement>) => {
    setSheet(false);
    ref.current?.click();
  };

  const toggleKnowledge = (value: boolean) => {
    if (!auth) {
      toast(t("login-require"), {
        description: t("knowledge.login"),
        action: { label: t("login"), onClick: goAuth },
      });
      return;
    }
    dispatch(setKnowledge(value));
  };

  // swipe up on the input (not while scrolling a long message) opens the
  // panel; the finger may leave the input, so follow it on the window
  const onPointerDown = (e: React.PointerEvent) => {
    const inText = (e.target as HTMLElement).tagName === "TEXTAREA";
    if (inText && input.trim().length > 0) return;
    swipe.current = { x: e.clientX, y: e.clientY };
    const move = (ev: PointerEvent) => {
      if (!swipe.current) return;
      const dy = swipe.current.y - ev.clientY;
      const dx = Math.abs(ev.clientX - swipe.current.x);
      if (dy > SwipeOpen && dx < dy) {
        done();
        (document.activeElement as HTMLElement | null)?.blur?.();
        setSheet(true);
      }
    };
    const done = () => {
      swipe.current = null;
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", done);
      window.removeEventListener("pointercancel", done);
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", done);
    window.addEventListener("pointercancel", done);
  };

  return (
    <div className={`m-composer-wrap`}>
      <div className={`m-composer`} onPointerDown={onPointerDown}>
        <span className={`m-grabber`} aria-hidden="true" />
        {(files.length > 0 || web || knowledge) && (
          <div className={`m-composer-top`}>
            <FileChips files={files} onRemove={onRemoveFile} />
            {(web || (knowledge && auth)) && (
              <div className={`flex flex-row flex-wrap gap-1.5`}>
                {web && (
                  <button
                    className={`m-pill`}
                    onClick={() => dispatch(toggleWeb())}
                    aria-label={`${t("chat.web-search")} ×`}
                  >
                    <Globe className={`h-3.5 w-3.5`} />
                    {t("chat.web-search")}
                    <X className={`h-3 w-3 opacity-60`} />
                  </button>
                )}
                {knowledge && auth && (
                  <button
                    className={`m-pill`}
                    onClick={() => dispatch(setKnowledge(false))}
                    aria-label={`${t("knowledge.title")} ×`}
                  >
                    <BookOpen className={`h-3.5 w-3.5`} />
                    {t("knowledge.title")}
                    <X className={`h-3 w-3 opacity-60`} />
                  </button>
                )}
              </div>
            )}
          </div>
        )}
        <div className={`m-composer-row`}>
          <button
            className={cn("m-icon-btn m-plus", sheet && "active")}
            onClick={() => setSheet(true)}
            aria-label={t("mobile.more")}
            title={t("mobile.more")}
          >
            <Plus className={`h-5 w-5`} />
          </button>
          <MobileModelPicker variant={`chip`} />
          <ChatInput
            compact
            className={cn("m-input", input.length === 0 && "m-input-empty")}
            target={target}
            value={input}
            onValueChange={setInput}
            onEnterPressed={onSend}
          />
          {working ? (
            <button
              className={`m-icon-btn m-send`}
              onClick={onCancel}
              aria-label={t("stop")}
              title={t("stop")}
            >
              <Square className={`h-3.5 w-3.5 fill-current`} />
            </button>
          ) : canSend ? (
            <button
              className={`m-icon-btn m-send`}
              onClick={onSend}
              aria-label={t("send")}
              title={t("send")}
            >
              <ArrowUp className={`h-5 w-5`} />
            </button>
          ) : (
            <div className={`m-voice`}>
              <VoiceAction onText={onVoiceText} onSend={onVoiceSend} />
            </div>
          )}
        </div>
      </div>

      <MobileSheet
        open={sheet}
        onOpenChange={setSheet}
        title={t("mobile.more")}
      >
        <div className={`grid grid-cols-4 gap-2 px-4 pb-3`}>
          <button className={`m-tile`} onClick={() => open(camera)}>
            <Camera className={`h-6 w-6`} />
            <span>{t("mobile.camera")}</span>
          </button>
          <button className={`m-tile`} onClick={() => open(photos)}>
            <ImageIcon className={`h-6 w-6`} />
            <span>{t("mobile.photos")}</span>
          </button>
          <button className={`m-tile`} onClick={() => open(anyFile)}>
            <Paperclip className={`h-6 w-6`} />
            <span>{t("mobile.files")}</span>
          </button>
          <button
            className={`m-tile`}
            onClick={() => {
              if (!auth) {
                toast(t("login-require"), {
                  action: { label: t("login"), onClick: goAuth },
                });
                return;
              }
              setSheet(false);
              setCalling(true);
            }}
          >
            <Phone className={`h-6 w-6`} />
            <span>{t("mobile.call")}</span>
          </button>
        </div>
        <div className={`mx-4 divide-y rounded-2xl border bg-background`}>
          <label className={`m-row`}>
            <Mic className={`h-5 w-5 shrink-0 text-muted-foreground`} />
            <span className={`flex min-w-0 flex-1 flex-col`}>
              <span className={`text-[15px]`}>{t("mobile.voice-chat")}</span>
              <span className={`text-xs text-muted-foreground`}>
                {t("mobile.voice-chat-desc")}
              </span>
            </span>
            <Switch
              checked={voiceChat}
              onCheckedChange={(v) => {
                dispatch(setVoiceChat(v));
                if (v)
                  toast.info(t("mobile.voice-chat"), {
                    description: t("mobile.voice-chat-on"),
                    duration: 6000,
                  });
              }}
            />
          </label>
          <label className={`m-row`}>
            <Globe className={`h-5 w-5 shrink-0 text-muted-foreground`} />
            <span className={`flex min-w-0 flex-1 flex-col`}>
              <span className={`text-[15px]`}>{t("chat.web-search")}</span>
              <span className={`text-xs text-muted-foreground`}>
                {t("mobile.web-desc")}
              </span>
            </span>
            <Switch
              checked={web}
              onCheckedChange={() => dispatch(toggleWeb())}
            />
          </label>
          <div className={`m-row`}>
            <BookOpen className={`h-5 w-5 shrink-0 text-muted-foreground`} />
            <span className={`flex min-w-0 flex-1 flex-col`}>
              <span className={`text-[15px]`}>{t("knowledge.title")}</span>
              <button
                className={`self-start text-xs text-primary`}
                onClick={() => {
                  if (!auth) return toggleKnowledge(true);
                  setSheet(false);
                  setManage(true);
                }}
              >
                {t("mobile.knowledge-manage")}
              </button>
            </span>
            <Switch
              checked={knowledge && auth}
              onCheckedChange={toggleKnowledge}
            />
          </div>
          <div className={`m-row`}>
            <EyeOff className={`h-5 w-5 shrink-0 text-muted-foreground`} />
            <span className={`flex min-w-0 flex-1 flex-col`}>
              <span className={`text-[15px]`}>{t("incognito.title")}</span>
              <span className={`text-xs text-muted-foreground`}>
                {t("incognito.short")}
              </span>
            </span>
            <Switch
              checked={incognito && auth}
              onCheckedChange={(value: boolean) => {
                if (!auth) {
                  toast(t("login-require"), {
                    action: { label: t("login"), onClick: goAuth },
                  });
                  return;
                }
                setIncognito(value);
                setSheet(false);
              }}
            />
          </div>
          <div className={`m-row`}>
            <Brain className={`h-5 w-5 shrink-0 text-muted-foreground`} />
            <span className={`flex min-w-0 flex-1 flex-col`}>
              <span className={`text-[15px]`}>{t("settings.effort")}</span>
              <span className={`text-xs text-muted-foreground`}>
                {t("mobile.effort-desc")}
              </span>
            </span>
            <div className={`m-seg`} role="radiogroup">
              {effortLevels.map((level) => (
                <button
                  key={level}
                  role="radio"
                  aria-checked={effort === level}
                  className={cn("m-seg-btn", effort === level && "active")}
                  onClick={() => dispatch(setEffort(level))}
                >
                  {t(`settings.effort-${level}`)}
                </button>
              ))}
            </div>
          </div>
          {pdfAllowed && (
            <label className={`m-row`}>
              <FileText className={`h-5 w-5 shrink-0 text-muted-foreground`} />
              <span className={`flex min-w-0 flex-1 flex-col`}>
                <span className={`text-[15px]`}>{t("file.native")}</span>
                <span className={`text-xs text-muted-foreground`}>
                  {t("mobile.pdf-desc")}
                </span>
              </span>
              <Switch
                checked={pdfNative}
                onCheckedChange={(v) => dispatch(setPdfNative(v))}
              />
            </label>
          )}
        </div>
        <p className={`px-5 pt-3 text-center text-xs text-muted-foreground`}>
          {t("mobile.photo-tip")}
        </p>
      </MobileSheet>

      <KnowledgeDialog open={manage} setOpen={setManage} />
      <RealtimeDialog open={calling} setOpen={setCalling} />

      {/* camera, photo library and any file; the chosen files go through the
          same upload as dropped files (FileProvider) */}
      <input
        ref={camera}
        type="file"
        accept="image/*"
        capture="environment"
        className={`hidden`}
        onChange={(e) => {
          pick(e.target.files);
          e.target.value = "";
        }}
      />
      <input
        ref={photos}
        type="file"
        accept="image/*"
        multiple
        className={`hidden`}
        onChange={(e) => {
          pick(e.target.files);
          e.target.value = "";
        }}
      />
      <input
        ref={anyFile}
        type="file"
        multiple
        className={`hidden`}
        onChange={(e) => {
          pick(e.target.files);
          e.target.value = "";
        }}
      />
    </div>
  );
}

export default MobileComposer;
