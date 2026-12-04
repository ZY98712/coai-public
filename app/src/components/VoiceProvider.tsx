import { ChatAction } from "@/components/home/assemblies/ChatAction.tsx";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { Loader2, Mic, Square } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { useSelector } from "react-redux";
import { selectAuthenticated } from "@/store/auth.ts";
import { goAuth } from "@/utils/app.ts";
import { transcribe } from "@/api/knowledge.ts";
import { getBooleanMemory, setBooleanMemory } from "@/utils/memory.ts";

// Voice input: record in the browser, the website turns the speech into
// text (charged by length, about 0.4 points a minute) and puts it into the
// input box, where it can be changed before sending.

const MaxSeconds = 5 * 60;

function recorderType(): { mime: string; ext: string } {
  const types = [
    { mime: "audio/webm;codecs=opus", ext: "webm" },
    { mime: "audio/webm", ext: "webm" },
    { mime: "audio/mp4", ext: "m4a" },
    { mime: "audio/ogg;codecs=opus", ext: "ogg" },
  ];
  for (const type of types) {
    if (
      typeof MediaRecorder !== "undefined" &&
      MediaRecorder.isTypeSupported?.(type.mime)
    )
      return type;
  }
  return { mime: "", ext: "webm" };
}

type VoiceActionProps = {
  // onText gets what was said; it returns true when the text was sent at
  // once (voice conversation), false when it was put in the input box
  onText: (text: string) => boolean | void | Promise<boolean | void>;
  // onSend sends the input box (the "发送" button on the notice)
  onSend?: () => void;
};

export function VoiceAction({ onText, onSend }: VoiceActionProps) {
  const { t } = useTranslation();
  const auth = useSelector(selectAuthenticated);
  const [state, setState] = useState<"idle" | "recording" | "busy">("idle");
  const [seconds, setSeconds] = useState(0);
  const recorder = useRef<MediaRecorder | null>(null);
  const timer = useRef<number | null>(null);

  useEffect(() => () => stopTracks(), []);

  function stopTracks() {
    if (timer.current) window.clearInterval(timer.current);
    timer.current = null;
    recorder.current?.stream.getTracks().forEach((track) => track.stop());
  }

  async function start() {
    if (!auth) {
      toast(t("login-require"), {
        description: t("voice.login"),
        action: { label: t("login"), onClick: goAuth },
      });
      return;
    }
    if (
      !navigator.mediaDevices?.getUserMedia ||
      typeof MediaRecorder === "undefined"
    ) {
      toast.error(t("voice.unsupported"));
      return;
    }
    if (!getBooleanMemory("voice_tip", false)) {
      setBooleanMemory("voice_tip", true);
      toast.info(t("voice.first-title"), {
        description: t("voice.first-desc"),
        duration: 8000,
      });
    }

    let stream: MediaStream;
    try {
      stream = await navigator.mediaDevices.getUserMedia({ audio: true });
    } catch (e) {
      toast.error(t("voice.denied"), { description: t("voice.denied-desc") });
      return;
    }

    const type = recorderType();
    const rec = new MediaRecorder(
      stream,
      type.mime ? { mimeType: type.mime } : undefined,
    );
    const chunks: Blob[] = [];
    rec.ondataavailable = (e) => e.data.size > 0 && chunks.push(e.data);
    rec.onstop = async () => {
      stopTracks();
      const blob = new Blob(chunks, {
        type: rec.mimeType || type.mime || "audio/webm",
      });
      if (blob.size < 1000) {
        setState("idle");
        toast.info(t("voice.too-short"));
        return;
      }
      setState("busy");
      const res = await transcribe(blob, `voice.${type.ext}`);
      setState("idle");
      if (!res.status) {
        toast.error(t("voice.failed"), { description: res.error });
        return;
      }
      const text = (res.text || "").trim();
      if (!text) {
        toast.info(t("voice.empty"));
        return;
      }
      const quota = (res.quota ?? 0).toFixed(2);
      if (await onText(text)) {
        toast.success(t("voice.sent"), {
          description: t("voice.sent-desc", { quota }),
        });
        return;
      }
      // the text waits in the input box: say so plainly, with a send button
      // (a customer thought "charged but no answer" when it was not sent)
      toast.success(t("voice.done"), {
        description: t("voice.done-desc", { quota }),
        duration: 10000,
        action: onSend ? { label: t("send"), onClick: onSend } : undefined,
      });
    };

    recorder.current = rec;
    rec.start(1000);
    setSeconds(0);
    setState("recording");
    timer.current = window.setInterval(() => {
      setSeconds((s) => {
        if (s + 1 >= MaxSeconds) stop();
        return s + 1;
      });
    }, 1000);
  }

  function stop() {
    if (recorder.current && recorder.current.state !== "inactive") {
      recorder.current.stop();
    }
  }

  const label =
    state === "recording"
      ? t("voice.stop", {
          time: `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(
            2,
            "0",
          )}`,
        })
      : state === "busy"
      ? t("voice.busy")
      : t("voice.start");

  return (
    <div className={`relative flex flex-row items-center`}>
      <ChatAction
        text={label}
        active={state !== "idle"}
        iconClassName={
          state === "recording"
            ? "text-red-500 fill-red-500 animate-pulse"
            : state === "busy"
            ? "animate-spin"
            : undefined
        }
        onClick={() =>
          state === "recording" ? stop() : state === "idle" && start()
        }
      >
        {state === "recording" ? (
          <Square />
        ) : state === "busy" ? (
          <Loader2 />
        ) : (
          <Mic />
        )}
      </ChatAction>
      {state === "recording" && (
        <span className={`text-xs text-red-500 tabular-nums mr-1 select-none`}>
          {Math.floor(seconds / 60)}:{String(seconds % 60).padStart(2, "0")}
        </span>
      )}
    </div>
  );
}
