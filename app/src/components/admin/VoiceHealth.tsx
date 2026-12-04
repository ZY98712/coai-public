import { useState } from "react";
import axios from "axios";
import { AlertTriangle, CalendarClock, Info } from "lucide-react";
import { useEffectAsync } from "@/utils/hook.ts";
import { Button } from "@/components/ui/button.tsx";

// Admin notice about the voice features (backend: manager.VoiceCheckAPI):
// a warning when voice input has no channel (customers get "没有可用的语音转
// 文字渠道"), and how to turn on live voice calls when they are off.
export default function VoiceHealth({ calls }: { calls?: boolean }) {
  const [check, setCheck] = useState<{
    transcribe: string;
    realtime: string[];
    transcribe_next?: boolean;
    speech_next?: boolean;
  } | null>(null);
  const [trial, setTrial] = useState("");
  const [trying, setTrying] = useState(false);
  useEffectAsync(async () => {
    try {
      const res = await axios.get("/admin/voice/check");
      if (res.data?.status)
        setCheck({
          transcribe: res.data.transcribe,
          realtime: res.data.realtime || [],
          transcribe_next: res.data.transcribe_next,
          speech_next: res.data.speech_next,
        });
    } catch {
      /* not shown */
    }
  }, []);
  // try the natural voice used after OpenAI shuts down tts-1 (19.75): one
  // sentence read by gpt-realtime-2.1-mini, charged to this admin account
  const tryVoice = async () => {
    setTrying(true);
    setTrial("");
    try {
      const res = await axios.post(
        "/audio/speech",
        {
          input: "你好，这是新的朗读方式。Hello, this is the new voice.",
          voice: "nova",
          engine: "realtime",
        },
        { responseType: "arraybuffer" },
      );
      const type = String(res.headers["content-type"] || "");
      if (type.includes("json")) {
        const body = JSON.parse(new TextDecoder().decode(res.data));
        setTrial(`试听失败：${body.error || "未知原因"}`);
        return;
      }
      const url = URL.createObjectURL(new Blob([res.data], { type }));
      await new Audio(url).play();
      setTrial(
        `试听成功，这一句扣了 ${Number(res.headers["x-quota"] || 0).toFixed(
          3,
        )} 点`,
      );
    } catch (e) {
      setTrial(`试听失败：${e instanceof Error ? e.message : String(e)}`);
    } finally {
      setTrying(false);
    }
  };

  if (!check) return null;
  const nextMissing = !check.transcribe_next || !check.speech_next;
  return (
    <>
      {calls && (
        <div
          className={`mb-4 flex items-start gap-2 rounded-xl border p-3 text-sm ${
            nextMissing
              ? "border-amber-500/40 bg-amber-500/10 text-amber-700 dark:text-amber-400"
              : "text-muted-foreground"
          }`}
        >
          <CalendarClock className={`mt-0.5 h-4 w-4 shrink-0`} />
          <div className={`flex flex-col gap-1.5`}>
            <span>
              OpenAI 停用语音模型：2027-01-06 起 tts-1 停用，自然人声自动改用
              gpt-realtime-2.1-mini
              {check.speech_next
                ? "（已就绪）"
                : "（还没加：请在 OpenAI 渠道的「模型」里加上 gpt-realtime-2.1-mini）"}
              ；2027-02-26 起 gpt-4o-mini-transcribe
              停用，语音输入和通话字幕自动改用 gpt-transcribe
              {check.transcribe_next
                ? "（已就绪）"
                : "（还没加：请在 OpenAI 渠道的「模型」里加上 gpt-transcribe）"}
              。网站到日期会自动切换。
            </span>
            {check.speech_next && (
              <span className={`flex flex-row flex-wrap items-center gap-2`}>
                <Button
                  size={`sm`}
                  variant={`outline`}
                  loading={trying}
                  onClick={tryVoice}
                >
                  试听新的自然人声
                </Button>
                <span className={`text-xs`}>
                  {trial ||
                    "现在就用新方式读一句话，扣你自己账号的点数（很少）"}
                </span>
              </span>
            )}
          </div>
        </div>
      )}
      {!check.transcribe && (
        <div
          className={`mb-4 flex items-start gap-2 rounded-xl border border-destructive/40 bg-destructive/10 p-3 text-sm text-destructive`}
        >
          <AlertTriangle className={`mt-0.5 h-4 w-4 shrink-0`} />
          <span>
            语音输入、语音对话现在用不了：OpenAI
            渠道的模型列表里没有语音转文字模型。请编辑 OpenAI
            渠道，在「模型」里加上 gpt-4o-mini-transcribe 和
            gpt-transcribe（建议同时加
            tts-1、gpt-realtime-2.1-mini），保存后立即生效。
          </span>
        </div>
      )}
      {calls && check.realtime.length === 0 && (
        <div
          className={`mb-4 flex items-start gap-2 rounded-xl border p-3 text-sm text-muted-foreground`}
        >
          <Info className={`mt-0.5 h-4 w-4 shrink-0`} />
          <span>
            实时语音通话还没开通：在 OpenAI 渠道的「模型」里加上
            gpt-realtime-2.1-mini（标准）和
            gpt-realtime-2.1（高级），保存后用户就能在聊天页发起通话。不用加到模型市场，价格按官方价自动换算。
          </span>
        </div>
      )}
    </>
  );
}
