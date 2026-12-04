import { useEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { useTranslation } from "react-i18next";
import { useSelector } from "react-redux";
import axios from "axios";
import { toast } from "sonner";
import { Mic, MicOff, PhoneOff, Phone, X, Headphones } from "lucide-react";
import { cn } from "@/components/ui/lib/utils.ts";
import {
  Caption,
  CallState,
  RealtimeCall,
  realtimeSupported,
} from "@/utils/realtime.ts";
import { ClaudeCall, VoiceCallState } from "@/utils/voicecall.ts";
import { getMemory, setMemory } from "@/utils/memory.ts";
import {
  selectSupportModels,
  useConversationActions,
  useMessageActions,
  useMessages,
} from "@/store/chat.ts";
import { Model } from "@/api/types.tsx";

// "语音通话": talk with the AI like a phone call, two ways (the user picks):
// - OpenAI realtime (utils/realtime.ts, manager/realtime.go): the model hears
//   and speaks itself; the most natural.
// - Claude (utils/voicecall.ts): speech to text, Claude answers in a new
//   conversation, the answer is read aloud (device voice for free, or the
//   natural voice charged per character).
// Before the call: the model, the voice and what a minute costs; during
// it: who is talking, captions, time and points spent; after it: the total.

type ModelItem = { id: string; available: boolean; per_minute: number };
type Engine = "realtime" | "claude";

const voices = ["marin", "cedar", "coral", "ash"];
const claudeVoices = ["nova", "shimmer", "onyx", "echo"];
// a call minute, roughly: three turns of 1500 tokens in (the voice note
// and what was said before) and 150 out; speech to text $0.003 a minute;
// the natural voice reads about 250 characters ($15 per million)
const sttPerMinute = 0.003 * 127.2;
const naturalPerMinute = 250 * (15 / 1e6) * 127.2;

function claudePerMinute(model: Model, natural: boolean): number | null {
  const price = model.price;
  if (!price || price.type !== "token-billing") return null;
  const turns = 3 * ((1500 * price.input + 150 * price.output) / 1000);
  return sttPerMinute + turns + (natural ? naturalPerMinute : 0);
}

const instructions =
  "你是 zmindai 网站的 AI 语音助手，正在和用户实时语音通话。" +
  "用自然、亲切的口语回答，简洁明了，一般几句话说完，用户要求详细时再展开；" +
  "用户说什么语言就用什么语言回答（默认中文）。不要念出 Markdown 符号、链接和代码。";

const maxClaudeCall = 30 * 60; // seconds

function clock(seconds: number): string {
  const m = Math.floor(seconds / 60);
  const s = seconds % 60;
  return `${m}:${s.toString().padStart(2, "0")}`;
}

type Props = { open: boolean; setOpen: (open: boolean) => void };

export default function RealtimeDialog({ open, setOpen }: Props) {
  const { t } = useTranslation();
  const [models, setModels] = useState<ModelItem[] | null>(null);
  const [model, setModel] = useState(() => getMemory("realtime_model"));
  const [voice, setVoice] = useState(
    () => getMemory("realtime_voice") || "marin",
  );
  const [engine, setEngine] = useState<Engine>(
    () => (getMemory("call_engine") as Engine) || "realtime",
  );
  const [claudeModel, setClaudeModel] = useState(() =>
    getMemory("call_claude_model"),
  );
  const [natural, setNatural] = useState(
    () => getMemory("call_claude_natural") === "true",
  );
  const [claudeVoice, setClaudeVoice] = useState(
    () => getMemory("call_claude_voice") || "nova",
  );
  const [stage, setStage] = useState<"setup" | "call" | "ended">("setup");
  const [state, setState] = useState<CallState | VoiceCallState>("connecting");
  const [captions, setCaptions] = useState<Caption[]>([]);
  const [points, setPoints] = useState(0);
  const [seconds, setSeconds] = useState(0);
  const [muted, setMuted] = useState(false);
  const [error, setError] = useState("");
  const level = useRef(0);
  const orb = useRef<HTMLDivElement>(null);
  const call = useRef<RealtimeCall | ClaudeCall | null>(null);
  const captionsEnd = useRef<HTMLDivElement>(null);

  // the Claude call talks through the chat: always the latest actions
  // (the new conversation gets its number after the first message)
  const messages = useMessages();
  const actions = useMessageActions();
  const { toggle } = useConversationActions();
  const latest = useRef({ messages, actions });
  latest.current = { messages, actions };
  const answerFrom = useRef(Infinity); // index of the answer being written
  const callFrom = useRef(0); // first message of this call
  const [mediaPoints, setMediaPoints] = useState(0);

  const supportModels = useSelector(selectSupportModels);
  const claudeModels = useMemo(
    () =>
      supportModels
        .filter((m) => /^claude-(haiku|sonnet|opus)-/.test(m.id))
        .sort((a, b) => {
          const rank = (id: string) =>
            id.includes("haiku") ? 0 : id.includes("sonnet") ? 1 : 2;
          return rank(a.id) - rank(b.id);
        }),
    [supportModels],
  );

  // the realtime models the site has turned on, with the price of a minute
  useEffect(() => {
    if (!open) return;
    setStage("setup");
    setError("");
    axios
      .get("/realtime/models")
      .then((res) => {
        const list = (res.data?.data || []) as ModelItem[];
        setModels(list);
        const usable = list.filter((m) => m.available);
        if (!usable.find((m) => m.id === model)) {
          // the cheaper one by default
          const mini = usable.find((m) => m.id.includes("mini"));
          setModel((mini || usable[0])?.id || "");
        }
      })
      .catch(() => setModels([]));
  }, [open]);

  useEffect(() => {
    if (claudeModels.length && !claudeModels.find((m) => m.id === claudeModel))
      setClaudeModel(
        (claudeModels.find((m) => m.id.includes("sonnet")) || claudeModels[0])
          .id,
      );
  }, [claudeModels]);

  const usable = (models || []).filter((m) => m.available);
  const hasRealtime = usable.length > 0;
  const hasClaude = claudeModels.length > 0;
  const current = usable.find((m) => m.id === model);
  const currentClaude = claudeModels.find((m) => m.id === claudeModel);
  // only offer what the site has
  const shown: Engine =
    engine === "claude"
      ? hasClaude
        ? "claude"
        : "realtime"
      : hasRealtime || !hasClaude
      ? "realtime"
      : "claude";

  // timer while the call runs; the Claude call ends after 30 minutes
  useEffect(() => {
    if (stage !== "call" || state === "connecting") return;
    const timer = window.setInterval(() => setSeconds((s) => s + 1), 1000);
    return () => window.clearInterval(timer);
  }, [stage, state === "connecting"]);
  useEffect(() => {
    if (seconds >= maxClaudeCall && call.current instanceof ClaudeCall) {
      setError(t("realtime.claude-limit"));
      call.current.stop();
    }
  }, [seconds]);

  // the orb follows the voice (no re-render per audio frame)
  useEffect(() => {
    if (stage !== "call") return;
    let frame = 0;
    const tick = () => {
      if (orb.current)
        orb.current.style.transform = `scale(${
          1 + Math.min(level.current * 1.6, 0.6)
        })`;
      level.current *= 0.85;
      frame = requestAnimationFrame(tick);
    };
    frame = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(frame);
  }, [stage]);

  useEffect(() => {
    captionsEnd.current?.scrollIntoView({ block: "end" });
  }, [captions]);

  // the Claude call: read the answer as it is written, add up what it cost
  useEffect(() => {
    const c = call.current;
    if (!(c instanceof ClaudeCall)) return;
    const index = messages.length - 1;
    const last = messages[index];
    if (last && last.role === "assistant" && index >= answerFrom.current)
      c.feed(last.content, last.end !== false);
    const chat = messages
      .slice(callFrom.current)
      .reduce(
        (sum, m) => sum + (m.role === "assistant" ? Number(m.quota) || 0 : 0),
        0,
      );
    setPoints(mediaPoints + chat);
  }, [messages, mediaPoints]);

  // closing the panel hangs up
  useEffect(() => {
    if (!open) call.current?.stop();
  }, [open]);
  useEffect(() => () => call.current?.stop(), []);

  const begin = () => {
    setCaptions([]);
    setPoints(0);
    setMediaPoints(0);
    setSeconds(0);
    setMuted(false);
    setError("");
    setState("connecting");
    setStage("call");
  };

  const fail = (e: unknown) => {
    call.current?.stop();
    const denied = e instanceof DOMException && e.name === "NotAllowedError";
    setError(denied ? t("realtime.mic-denied") : String(e));
  };

  const startRealtime = async () => {
    setMemory("realtime_model", model);
    setMemory("realtime_voice", voice);
    begin();
    const c = new RealtimeCall(model, voice, instructions, {
      onState: (s) => {
        setState(s);
        if (s === "ended") setStage("ended");
      },
      onCaption: setCaptions,
      onUsage: (total) => setPoints(total),
      onError: (message) => setError(message),
      onLevel: (l) => (level.current = Math.max(level.current, l)),
    });
    call.current = c;
    try {
      await c.start();
    } catch (e) {
      fail(e);
    }
  };

  const startClaude = async () => {
    setMemory("call_claude_model", claudeModel);
    setMemory("call_claude_natural", natural ? "true" : "false");
    setMemory("call_claude_voice", claudeVoice);
    // the call is its own conversation
    if (latest.current.messages.length > 0) await toggle(-1);
    callFrom.current = 0;
    answerFrom.current = Infinity;
    begin();
    const c = new ClaudeCall(natural, claudeVoice, {
      onState: (s) => {
        setState(s);
        if (s === "ended") setStage("ended");
      },
      onCaption: setCaptions,
      onUsage: setMediaPoints,
      onError: (message) => setError(message),
      onLevel: (l) => (level.current = Math.max(level.current, l)),
      ask: async (text) => {
        setError("");
        answerFrom.current = latest.current.messages.length + 1;
        return await latest.current.actions.send(text, claudeModel, undefined, {
          voice: true,
          effort: "saving",
        });
      },
      stopAnswer: () => latest.current.actions.stop(),
    });
    call.current = c;
    try {
      await c.start();
    } catch (e) {
      fail(e);
    }
  };

  const start = () => {
    if (!realtimeSupported()) {
      toast.error(t("realtime.unsupported"));
      return;
    }
    setMemory("call_engine", shown);
    if (shown === "claude") startClaude();
    else startRealtime();
  };

  const hangUp = () => call.current?.stop();

  if (!open) return null;

  return createPortal(
    <div className={`realtime-overlay`} role="dialog" aria-modal="true">
      <div className={`realtime-panel`}>
        <button
          className={`realtime-close`}
          aria-label={t("close")}
          onClick={() => {
            hangUp();
            setOpen(false);
          }}
        >
          <X className={`h-5 w-5`} />
        </button>

        {stage === "setup" && (
          <div className={`flex flex-col gap-4`}>
            <div
              className={`flex flex-col items-center gap-2 pt-2 text-center`}
            >
              <div className={`realtime-icon`}>
                <Phone className={`h-7 w-7`} />
              </div>
              <h2 className={`text-xl font-semibold`}>{t("realtime.title")}</h2>
            </div>

            {models === null ? (
              <p className={`text-center text-sm text-muted-foreground`}>…</p>
            ) : !hasRealtime && !hasClaude ? (
              <p className={`rounded-xl bg-muted p-3 text-sm`}>
                {t("realtime.not-enabled")}
              </p>
            ) : (
              <>
                {hasRealtime && hasClaude && (
                  <div className={`realtime-tabs`} role="tablist">
                    {(["realtime", "claude"] as Engine[]).map((e) => (
                      <button
                        key={e}
                        role="tab"
                        aria-selected={shown === e}
                        className={cn(shown === e && "active")}
                        onClick={() => setEngine(e)}
                      >
                        {t(`realtime.engine-${e}`)}
                      </button>
                    ))}
                  </div>
                )}
                <p className={`text-center text-sm text-muted-foreground`}>
                  {t(
                    shown === "claude"
                      ? "realtime.intro-claude"
                      : "realtime.intro",
                  )}
                </p>

                {shown === "realtime" ? (
                  <>
                    <div className={`flex flex-col gap-2`}>
                      <span className={`text-sm font-medium`}>
                        {t("realtime.model")}
                      </span>
                      {usable.map((m) => (
                        <button
                          key={m.id}
                          className={cn(
                            "realtime-option",
                            m.id === model && "active",
                          )}
                          onClick={() => setModel(m.id)}
                        >
                          <span className={`flex flex-col items-start`}>
                            <span className={`font-medium`}>
                              {t(
                                m.id.includes("mini")
                                  ? "realtime.model-mini"
                                  : "realtime.model-best",
                              )}
                            </span>
                            <span
                              className={`font-mono text-xs text-muted-foreground`}
                            >
                              {m.id}
                            </span>
                          </span>
                          <span className={`text-right text-sm`}>
                            {t("realtime.per-minute", {
                              points: m.per_minute.toFixed(1),
                              yuan: (m.per_minute / 10).toFixed(2),
                            })}
                          </span>
                        </button>
                      ))}
                    </div>
                    <div className={`flex flex-col gap-2`}>
                      <span className={`text-sm font-medium`}>
                        {t("realtime.voice")}
                      </span>
                      <div className={`grid grid-cols-4 gap-2`}>
                        {voices.map((v) => (
                          <button
                            key={v}
                            className={cn(
                              "realtime-chip",
                              v === voice && "active",
                            )}
                            onClick={() => setVoice(v)}
                          >
                            {t(`realtime.voice-${v}`)}
                          </button>
                        ))}
                      </div>
                    </div>
                    <ul
                      className={`list-disc space-y-1 pl-5 text-xs text-muted-foreground`}
                    >
                      <li>{t("realtime.tip-cost")}</li>
                      <li>{t("realtime.tip-limit")}</li>
                      <li className={`flex items-center gap-1`}>
                        <Headphones className={`inline h-3.5 w-3.5`} />
                        {t("realtime.tip-headphones")}
                      </li>
                    </ul>
                  </>
                ) : (
                  <>
                    <div className={`flex flex-col gap-2`}>
                      <span className={`text-sm font-medium`}>
                        {t("realtime.model")}
                      </span>
                      {claudeModels.map((m) => {
                        const minute = claudePerMinute(m, natural);
                        return (
                          <button
                            key={m.id}
                            className={cn(
                              "realtime-option",
                              m.id === claudeModel && "active",
                            )}
                            onClick={() => setClaudeModel(m.id)}
                          >
                            <span className={`flex flex-col items-start`}>
                              <span className={`font-medium`}>
                                {t(
                                  m.id.includes("haiku")
                                    ? "realtime.claude-fast"
                                    : m.id.includes("sonnet")
                                    ? "realtime.claude-smart"
                                    : "realtime.claude-best",
                                )}
                              </span>
                              <span
                                className={`font-mono text-xs text-muted-foreground`}
                              >
                                {m.id}
                              </span>
                            </span>
                            {minute !== null && (
                              <span className={`text-right text-sm`}>
                                {t("realtime.per-minute", {
                                  points: minute.toFixed(1),
                                  yuan: (minute / 10).toFixed(2),
                                })}
                              </span>
                            )}
                          </button>
                        );
                      })}
                    </div>
                    <div className={`flex flex-col gap-2`}>
                      <span className={`text-sm font-medium`}>
                        {t("realtime.read-aloud")}
                      </span>
                      <div className={`grid grid-cols-2 gap-2`}>
                        {[false, true].map((n) => (
                          <button
                            key={String(n)}
                            className={cn(
                              "realtime-chip",
                              n === natural && "active",
                            )}
                            onClick={() => setNatural(n)}
                          >
                            {t(
                              n
                                ? "realtime.voice-natural"
                                : "realtime.voice-device",
                            )}
                          </button>
                        ))}
                      </div>
                      {natural && (
                        <div className={`grid grid-cols-4 gap-2`}>
                          {claudeVoices.map((v) => (
                            <button
                              key={v}
                              className={cn(
                                "realtime-chip",
                                v === claudeVoice && "active",
                              )}
                              onClick={() => setClaudeVoice(v)}
                            >
                              {t(`realtime.voice-${v}`)}
                            </button>
                          ))}
                        </div>
                      )}
                    </div>
                    <ul
                      className={`list-disc space-y-1 pl-5 text-xs text-muted-foreground`}
                    >
                      <li>{t("realtime.claude-cost")}</li>
                      <li>{t("realtime.claude-history")}</li>
                      <li className={`flex items-center gap-1`}>
                        <Headphones className={`inline h-3.5 w-3.5`} />
                        {t("realtime.tip-headphones")}
                      </li>
                    </ul>
                  </>
                )}
                <button
                  className={`realtime-start`}
                  onClick={start}
                  disabled={shown === "claude" ? !currentClaude : !current}
                >
                  <Phone className={`h-5 w-5`} />
                  {t("realtime.start")}
                </button>
              </>
            )}
          </div>
        )}

        {stage === "call" && (
          <div className={`flex h-full flex-col items-center gap-4`}>
            <div className={`text-sm text-muted-foreground`}>
              {clock(seconds)} ·{" "}
              {t("realtime.spent", { points: points.toFixed(2) })}
            </div>
            <div className={`realtime-orb-wrap`}>
              <div ref={orb} className={cn("realtime-orb", `is-${state}`)} />
            </div>
            <div className={`text-base font-medium`}>
              {muted ? t("realtime.state-muted") : t(`realtime.state-${state}`)}
            </div>
            {error && (
              <p className={`text-center text-sm text-destructive`}>{error}</p>
            )}
            <div className={`realtime-captions`}>
              {captions.map((c) => (
                <p key={c.id} className={cn("realtime-caption", c.role)}>
                  {c.text}
                </p>
              ))}
              <div ref={captionsEnd} />
            </div>
            <div className={`flex items-center gap-6 pb-2`}>
              <button
                className={cn("realtime-round", muted && "active")}
                aria-label={muted ? t("realtime.unmute") : t("realtime.mute")}
                onClick={() => {
                  call.current?.setMuted(!muted);
                  setMuted(!muted);
                }}
              >
                {muted ? (
                  <MicOff className={`h-6 w-6`} />
                ) : (
                  <Mic className={`h-6 w-6`} />
                )}
              </button>
              <button
                className={`realtime-round hangup`}
                aria-label={t("realtime.hang-up")}
                onClick={hangUp}
              >
                <PhoneOff className={`h-6 w-6`} />
              </button>
            </div>
          </div>
        )}

        {stage === "ended" && (
          <div className={`flex flex-col items-center gap-4 py-6 text-center`}>
            <h2 className={`text-xl font-semibold`}>{t("realtime.ended")}</h2>
            <p className={`text-sm text-muted-foreground`}>
              {t("realtime.summary", {
                time: clock(seconds),
                points: points.toFixed(2),
              })}
            </p>
            {call.current instanceof ClaudeCall && (
              <p className={`text-xs text-muted-foreground`}>
                {t("realtime.claude-saved")}
              </p>
            )}
            {error && <p className={`text-sm text-destructive`}>{error}</p>}
            <div className={`flex gap-3`}>
              <button
                className={`realtime-start`}
                onClick={() => setStage("setup")}
              >
                <Phone className={`h-5 w-5`} />
                {t("realtime.again")}
              </button>
              <button
                className={`realtime-secondary`}
                onClick={() => setOpen(false)}
              >
                {t("close")}
              </button>
            </div>
          </div>
        )}
      </div>
    </div>,
    document.body,
  );
}
