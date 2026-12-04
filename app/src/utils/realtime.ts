import { tokenField, websocketEndpoint } from "@/conf/bootstrap.ts";
import i18n from "@/i18n.ts";
import { getMemory } from "@/utils/memory.ts";

// A realtime voice call (OpenAI Realtime API through the site, /realtime):
// the microphone is sent as 24 kHz 16-bit PCM, the model's voice is played
// as it arrives, and talking over the model interrupts it. The site charges
// each answer and reports the running total ("coai.usage").

export type CallState =
  | "connecting"
  | "listening" // waiting for the user
  | "hearing" // the user is talking
  | "speaking" // the model is talking
  | "ended";

export type Caption = { id: string; role: "user" | "ai"; text: string };

export type CallEvents = {
  onState: (state: CallState) => void;
  onCaption: (captions: Caption[]) => void;
  onUsage: (total: number, balance: number) => void;
  onError: (message: string) => void;
  onLevel: (level: number) => void; // 0..1, the louder of both sides
};

const Rate = 24000;

// the capture worklet: float samples → 16-bit PCM in 100 ms pieces,
// resampled when the device does not run at 24 kHz
const workletSource = `
class Capture extends AudioWorkletProcessor {
  constructor(options) {
    super();
    this.ratio = sampleRate / ${Rate};
    this.pos = 0;
    this.buffer = new Int16Array(${Rate / 10});
    this.fill = 0;
  }
  process(inputs) {
    const input = inputs[0] && inputs[0][0];
    if (!input) return true;
    let level = 0;
    for (let i = 0; i < input.length; i++) level = Math.max(level, Math.abs(input[i]));
    while (this.pos < input.length) {
      const s = Math.max(-1, Math.min(1, input[Math.floor(this.pos)]));
      this.buffer[this.fill++] = s < 0 ? s * 0x8000 : s * 0x7fff;
      if (this.fill === this.buffer.length) {
        this.port.postMessage({ pcm: this.buffer.buffer.slice(0), level });
        this.fill = 0;
      }
      this.pos += this.ratio;
    }
    this.pos -= input.length;
    return true;
  }
}
registerProcessor("coai-capture", Capture);
`;

function toBase64(buffer: ArrayBuffer): string {
  const bytes = new Uint8Array(buffer);
  let binary = "";
  for (let i = 0; i < bytes.length; i += 0x8000) {
    binary += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  }
  return btoa(binary);
}

function fromBase64(data: string): Int16Array {
  const binary = atob(data);
  const bytes = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i);
  return new Int16Array(bytes.buffer, 0, Math.floor(bytes.length / 2));
}

export function realtimeSupported(): boolean {
  return (
    typeof window !== "undefined" &&
    !!navigator.mediaDevices?.getUserMedia &&
    typeof AudioWorkletNode !== "undefined" &&
    typeof WebSocket !== "undefined"
  );
}

export class RealtimeCall {
  private ws: WebSocket | null = null;
  private ctx: AudioContext | null = null;
  private stream: MediaStream | null = null;
  private worklet: AudioWorkletNode | null = null;
  private playing: AudioBufferSourceNode[] = [];
  private playAt = 0;
  private outLevel = 0;
  private captions: Caption[] = [];
  private state: CallState = "connecting";
  private ended = false;
  muted = false;

  constructor(
    private model: string,
    private voice: string,
    private instructions: string,
    private events: CallEvents,
  ) {}

  private setState(state: CallState) {
    if (this.state === state || this.ended) return;
    this.state = state;
    this.events.onState(state);
  }

  private send(event: Record<string, unknown>) {
    if (this.ws?.readyState === WebSocket.OPEN)
      this.ws.send(JSON.stringify(event));
  }

  private caption(
    id: string,
    role: Caption["role"],
    text: string,
    append: boolean,
  ) {
    const found = this.captions.find((c) => c.id === id);
    if (found) found.text = append ? found.text + text : text;
    else this.captions.push({ id, role, text });
    this.captions = this.captions.slice(-12);
    this.events.onCaption([...this.captions]);
  }

  async start() {
    // the microphone first: the browser asks for permission here
    this.stream = await navigator.mediaDevices.getUserMedia({
      audio: {
        echoCancellation: true,
        noiseSuppression: true,
        autoGainControl: true,
        channelCount: 1,
      },
    });
    // hung up while the browser asked for the microphone: let it go (stop()
    // ran before there was anything to stop, and the microphone stayed on)
    if (this.releaseIfEnded()) return;
    try {
      this.ctx = new AudioContext({ sampleRate: Rate });
    } catch {
      this.ctx = new AudioContext();
    }
    if (this.ctx.state === "suspended") await this.ctx.resume();
    const url = URL.createObjectURL(
      new Blob([workletSource], { type: "application/javascript" }),
    );
    await this.ctx.audioWorklet.addModule(url);
    URL.revokeObjectURL(url);
    if (this.releaseIfEnded()) return;

    this.ws = new WebSocket(`${websocketEndpoint}/realtime`);
    this.ws.onopen = () =>
      this.send({
        type: "coai.auth",
        token: getMemory(tokenField),
        model: this.model,
      });
    this.ws.onmessage = (e) => this.onMessage(e.data);
    this.ws.onclose = () => this.stop();
    this.ws.onerror = () => {
      if (this.state === "connecting")
        this.events.onError(i18n.t("voice-call.connect-failed"));
    };
  }

  private releaseIfEnded(): boolean {
    if (!this.ended) return false;
    this.stream?.getTracks().forEach((t) => t.stop());
    this.ctx?.close().catch(() => undefined);
    return true;
  }

  private beginAudio() {
    if (!this.ctx || !this.stream) return;
    const source = this.ctx.createMediaStreamSource(this.stream);
    this.worklet = new AudioWorkletNode(this.ctx, "coai-capture");
    this.worklet.port.onmessage = (e) => {
      const { pcm, level } = e.data as { pcm: ArrayBuffer; level: number };
      this.events.onLevel(Math.max(this.muted ? 0 : level, this.outLevel));
      if (!this.muted)
        this.send({ type: "input_audio_buffer.append", audio: toBase64(pcm) });
    };
    source.connect(this.worklet);
    // the worklet must reach the output to run; it writes silence
    const sink = this.ctx.createGain();
    sink.gain.value = 0;
    this.worklet.connect(sink).connect(this.ctx.destination);
  }

  private onMessage(raw: string) {
    let ev: any;
    try {
      ev = JSON.parse(raw);
    } catch {
      return;
    }
    switch (ev.type) {
      case "coai.ready":
        this.send({
          type: "session.update",
          session: {
            type: "realtime",
            output_modalities: ["audio"],
            instructions: this.instructions,
            audio: {
              input: {
                format: { type: "audio/pcm", rate: Rate },
                turn_detection: { type: "semantic_vad" },
                transcription: { model: "gpt-4o-mini-transcribe" },
              },
              output: {
                format: { type: "audio/pcm", rate: Rate },
                voice: this.voice,
              },
            },
          },
        });
        this.beginAudio();
        this.setState("listening");
        break;
      case "coai.usage":
        this.events.onUsage(Number(ev.total) || 0, Number(ev.balance) || 0);
        break;
      case "input_audio_buffer.speech_started":
        this.interrupt();
        this.setState("hearing");
        break;
      case "input_audio_buffer.speech_stopped":
        this.setState("listening");
        break;
      case "conversation.item.input_audio_transcription.completed":
        if (ev.transcript?.trim())
          this.caption(`u-${ev.item_id}`, "user", ev.transcript.trim(), false);
        break;
      case "response.output_audio.delta":
      case "response.audio.delta":
        this.play(ev.delta);
        this.setState("speaking");
        break;
      case "response.output_audio_transcript.delta":
      case "response.audio_transcript.delta":
        this.caption(
          `a-${ev.response_id || ev.item_id}`,
          "ai",
          ev.delta || "",
          true,
        );
        break;
      case "response.done":
        if (this.state === "speaking" && this.playing.length === 0)
          this.setState("listening");
        break;
      case "error":
        if (ev.error?.code === "response_cancel_not_active") break;
        this.events.onError(ev.error?.message || i18n.t("voice-call.error"));
        if (
          [
            "insufficient_quota",
            "authentication_error",
            "model_not_available",
            "upstream_error",
            "session_expired",
            "invalid_request_error",
          ].includes(ev.error?.code) &&
          this.state === "connecting"
        )
          this.stop();
        break;
    }
  }

  private play(delta: string) {
    if (!this.ctx || !delta) return;
    const pcm = fromBase64(delta);
    if (pcm.length === 0) return;
    const buffer = this.ctx.createBuffer(1, pcm.length, Rate);
    const data = buffer.getChannelData(0);
    let level = 0;
    for (let i = 0; i < pcm.length; i++) {
      data[i] = pcm[i] / 0x8000;
      level = Math.max(level, Math.abs(data[i]));
    }
    this.outLevel = level;
    const node = this.ctx.createBufferSource();
    node.buffer = buffer;
    node.connect(this.ctx.destination);
    const now = this.ctx.currentTime;
    this.playAt = Math.max(this.playAt, now + 0.05);
    node.start(this.playAt);
    this.playAt += buffer.duration;
    this.playing.push(node);
    node.onended = () => {
      this.playing = this.playing.filter((n) => n !== node);
      if (this.playing.length === 0) {
        this.outLevel = 0;
        if (this.state === "speaking") this.setState("listening");
      }
    };
  }

  // the user talks over the model: stop its voice at once (the server
  // cancels the rest of the answer)
  private interrupt() {
    for (const node of this.playing) {
      try {
        node.stop();
      } catch {
        /* already stopped */
      }
    }
    this.playing = [];
    this.outLevel = 0;
    if (this.ctx) this.playAt = this.ctx.currentTime;
  }

  setMuted(muted: boolean) {
    this.muted = muted;
  }

  stop() {
    if (this.ended) return;
    this.interrupt();
    this.setState("ended");
    this.ended = true;
    this.events.onState("ended");
    try {
      this.ws?.close();
    } catch {
      /* closed */
    }
    this.worklet?.disconnect();
    this.stream?.getTracks().forEach((t) => t.stop());
    this.ctx?.close().catch(() => undefined);
    this.ws = null;
  }
}
