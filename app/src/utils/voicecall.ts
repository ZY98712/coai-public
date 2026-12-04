import axios from "axios";
import i18n from "@/i18n.ts";
import { plainText, speak, stopSpeaking } from "@/utils/speech.ts";
import { transcribe as speechToText } from "@/api/knowledge.ts";
import type { Caption } from "@/utils/realtime.ts";

// The Claude voice call ("Claude 语音通话"). Claude does not hear or speak
// (its API takes text, images and PDFs), so the call is built from three
// parts, each charged as usual:
//   1. the browser notices when the user starts and stops talking (a simple
//      voice detector on the microphone level) and sends each sentence to
//      /audio/transcribe (speech to text, about 0.4 points a minute);
//   2. the text goes to the chosen Claude model through the normal chat
//      (ask), so the call is saved as a conversation and charged like chat;
//   3. the answer is read aloud sentence by sentence while it is written:
//      with the device's own voice (free) or OpenAI's natural voice
//      (/audio/speech, charged per character) - the user's choice.
// Talking while Claude speaks stops its voice and its answer at once.

export type VoiceCallState =
  | "connecting"
  | "listening" // waiting for the user
  | "hearing" // the user is talking
  | "thinking" // turning speech into text, or waiting for the answer
  | "speaking" // reading the answer aloud
  | "ended";

export type VoiceCallEvents = {
  onState: (state: VoiceCallState) => void;
  onCaption: (captions: Caption[]) => void;
  onUsage: (points: number) => void; // speech to text + natural voice so far
  onError: (message: string) => void;
  onLevel: (level: number) => void; // 0..1
  ask: (text: string) => Promise<boolean>; // send to Claude
  stopAnswer: () => void; // stop the answer being written
};

const Rate = 16000;
const FrameSamples = 320; // 20 ms

// the capture worklet: the microphone at 16 kHz (averaged down from the
// device rate) in 20 ms frames, with their loudness
const workletSource = `
class Frames extends AudioWorkletProcessor {
  constructor() {
    super();
    this.ratio = sampleRate / ${Rate};
    this.t = 0; this.acc = 0; this.n = 0;
    this.buf = new Float32Array(${FrameSamples});
    this.fill = 0;
  }
  process(inputs) {
    const x = inputs[0] && inputs[0][0];
    if (!x) return true;
    for (let i = 0; i < x.length; i++) {
      this.acc += x[i]; this.n++; this.t += 1;
      if (this.t >= this.ratio) {
        this.t -= this.ratio;
        this.buf[this.fill++] = this.acc / this.n;
        this.acc = 0; this.n = 0;
        if (this.fill === ${FrameSamples}) {
          let sum = 0;
          for (let j = 0; j < ${FrameSamples}; j++) sum += this.buf[j] * this.buf[j];
          this.port.postMessage({ pcm: this.buf.slice(0), rms: Math.sqrt(sum / ${FrameSamples}) });
          this.fill = 0;
        }
      }
    }
    return true;
  }
}
registerProcessor("coai-voice-frames", Frames);
`;

// wav: 16-bit mono PCM, what /audio/transcribe passes to OpenAI
export function encodeWav(frames: Float32Array[], rate = Rate): Blob {
  const samples = frames.reduce((n, f) => n + f.length, 0);
  const buffer = new ArrayBuffer(44 + samples * 2);
  const view = new DataView(buffer);
  const text = (offset: number, s: string) => {
    for (let i = 0; i < s.length; i++)
      view.setUint8(offset + i, s.charCodeAt(i));
  };
  text(0, "RIFF");
  view.setUint32(4, 36 + samples * 2, true);
  text(8, "WAVE");
  text(12, "fmt ");
  view.setUint32(16, 16, true);
  view.setUint16(20, 1, true); // PCM
  view.setUint16(22, 1, true); // mono
  view.setUint32(24, rate, true);
  view.setUint32(28, rate * 2, true);
  view.setUint16(32, 2, true);
  view.setUint16(34, 16, true);
  text(36, "data");
  view.setUint32(40, samples * 2, true);
  let offset = 44;
  for (const frame of frames) {
    for (let i = 0; i < frame.length; i++) {
      const s = Math.max(-1, Math.min(1, frame[i]));
      view.setInt16(offset, s < 0 ? s * 0x8000 : s * 0x7fff, true);
      offset += 2;
    }
  }
  return new Blob([buffer], { type: "audio/wav" });
}

// splitSentences takes the finished sentences of a text being written
// (and the rest when it is done). A long stretch without a full stop is cut
// at a comma, so the voice can start early.
export function splitSentences(
  text: string,
  done: boolean,
): { sentences: string[]; used: number } {
  const sentences: string[] = [];
  let used = 0;
  const end = /[。！？!?；;\n]|[.](?=\s)/g;
  let m: RegExpExecArray | null;
  while ((m = end.exec(text))) {
    const piece = text.slice(used, m.index + 1).trim();
    used = m.index + 1;
    if (piece.replace(/[。！？!?；;.\s]/g, "")) sentences.push(piece);
  }
  let rest = text.slice(used);
  while (!done && rest.length > 60) {
    const comma = rest.slice(20, 80).search(/[，,、：:]/);
    if (comma < 0) break;
    const piece = rest.slice(0, 20 + comma + 1).trim();
    used += 20 + comma + 1;
    rest = text.slice(used);
    if (piece) sentences.push(piece);
  }
  if (done && rest.trim()) {
    sentences.push(rest.trim());
    used = text.length;
  }
  return { sentences, used };
}

type Spoken = { text: string; audio?: Promise<AudioBuffer | null> };

let active = false;
// inVoiceCall: the chat page does not read answers aloud itself meanwhile
export function inVoiceCall(): boolean {
  return active;
}

export class ClaudeCall {
  private ctx: AudioContext | null = null;
  private stream: MediaStream | null = null;
  private node: AudioWorkletNode | null = null;
  private state: VoiceCallState = "connecting";
  private ended = false;
  muted = false;

  // voice detection
  private noise = 0.01;
  private talking = false;
  private recent: boolean[] = []; // the last frames: loud enough or not
  private below = 0;
  private preroll: Float32Array[] = [];
  private utterance: Float32Array[] = [];

  // what was said, turned into text in order
  private chain: Promise<void> = Promise.resolve();
  private transcribing = 0;
  private heard = "";

  // the answer
  private answering = false;
  private spokenUpTo = 0;
  private turn = 0;
  private queue: Spoken[] = [];
  private playing = false;
  private generation = 0; // bumped on interruption: stale audio is dropped
  private source: AudioBufferSourceNode | null = null;
  private finishPiece: (() => void) | null = null;
  private outLevel = 0;

  private captions: Caption[] = [];
  private points = 0;
  private warnedVoice = false;

  constructor(
    private natural: boolean,
    private voice: string,
    private events: VoiceCallEvents,
  ) {}

  private refresh() {
    if (this.ended) return;
    const state: VoiceCallState = this.talking
      ? "hearing"
      : this.playing
      ? "speaking"
      : this.transcribing > 0 || this.answering || this.heard
      ? "thinking"
      : "listening";
    if (state !== this.state) {
      this.state = state;
      this.events.onState(state);
    }
  }

  private caption(id: string, role: Caption["role"], text: string) {
    const found = this.captions.find((c) => c.id === id);
    if (found) found.text = text;
    else this.captions.push({ id, role, text });
    this.captions = this.captions.slice(-12);
    this.events.onCaption([...this.captions]);
  }

  private spend(points: number) {
    if (!(points > 0)) return;
    this.points += points;
    this.events.onUsage(this.points);
  }

  async start() {
    active = true;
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
    this.ctx = new AudioContext();
    if (this.ctx.state === "suspended") await this.ctx.resume();
    const url = URL.createObjectURL(
      new Blob([workletSource], { type: "application/javascript" }),
    );
    await this.ctx.audioWorklet.addModule(url);
    URL.revokeObjectURL(url);
    if (this.releaseIfEnded()) return;
    const source = this.ctx.createMediaStreamSource(this.stream);
    this.node = new AudioWorkletNode(this.ctx, "coai-voice-frames");
    this.node.port.onmessage = (e) => {
      const { pcm, rms } = e.data as { pcm: Float32Array; rms: number };
      this.onFrame(pcm, rms);
    };
    source.connect(this.node);
    const sink = this.ctx.createGain();
    sink.gain.value = 0;
    this.node.connect(sink).connect(this.ctx.destination);
    this.refresh();
  }

  private releaseIfEnded(): boolean {
    if (!this.ended) return false;
    this.stream?.getTracks().forEach((t) => t.stop());
    this.ctx?.close().catch(() => undefined);
    return true;
  }

  private onFrame(pcm: Float32Array, rms: number) {
    if (this.ended) return;
    this.events.onLevel(
      Math.max(this.muted ? 0 : Math.min(1, rms * 8), this.outLevel),
    );
    this.outLevel *= 0.9;
    if (this.muted) return;
    // Claude's own voice can reach the microphone (loudspeakers): while it
    // speaks, it takes a louder and longer sound to count as the user
    const busy = this.playing;
    if (!this.talking)
      this.noise =
        rms < this.noise
          ? this.noise * 0.9 + rms * 0.1
          : this.noise * 0.995 + rms * 0.005;
    const on = Math.max(busy ? 0.05 : 0.018, this.noise * (busy ? 5 : 3));

    if (!this.talking) {
      this.preroll.push(pcm);
      if (this.preroll.length > 15) this.preroll.shift(); // 300 ms before
      // speech has short dips between syllables: count the loud frames of
      // the last 200 ms (300 ms while Claude speaks) instead of a run
      this.recent.push(rms > on);
      if (this.recent.length > 15) this.recent.shift();
      const window = this.recent.slice(busy ? -15 : -10);
      const loud = window.filter(Boolean).length;
      if (window.length >= (busy ? 15 : 10) && loud >= (busy ? 10 : 6)) {
        this.talking = true;
        this.utterance = this.preroll;
        this.preroll = [];
        this.recent = [];
        this.below = 0;
        this.interrupt();
        this.refresh();
      }
      return;
    }
    this.utterance.push(pcm);
    this.below = rms < on * 0.6 ? this.below + 1 : 0;
    // the user stopped: 0.8 s of quiet (or 30 s of talking)
    if (this.below >= 40 || this.utterance.length >= 1500) {
      const frames = this.utterance;
      const voiced = frames.length - this.below;
      this.utterance = [];
      this.talking = false;
      this.below = 0;
      if (voiced >= 18) this.transcribe(frames);
      else this.flush();
      this.refresh();
    }
  }

  // the user talks: stop Claude's voice and the answer being written
  private interrupt() {
    if (!this.answering && !this.playing && this.queue.length === 0) return;
    this.generation++;
    this.queue = [];
    if (this.answering) {
      this.answering = false;
      this.events.stopAnswer();
    }
    this.stopVoice();
  }

  private stopVoice() {
    try {
      this.source?.stop();
    } catch {
      /* already stopped */
    }
    this.source = null;
    stopSpeaking();
    const finish = this.finishPiece;
    this.finishPiece = null;
    finish?.();
    this.playing = false;
    this.outLevel = 0;
  }

  private transcribe(frames: Float32Array[]) {
    this.transcribing++;
    const wav = encodeWav(frames);
    this.chain = this.chain.then(async () => {
      try {
        const res = await speechToText(wav, "speech.wav");
        if (!res.status) throw new Error(res.error || "");
        this.spend(Number(res.quota) || 0);
        const text = String(res.text || "").trim();
        if (text) this.heard = this.heard ? `${this.heard} ${text}` : text;
      } catch (e) {
        const message = e instanceof Error ? e.message : "";
        this.events.onError(message || i18n.t("voice-call.not-heard"));
      } finally {
        this.transcribing--;
      }
      this.flush();
    });
  }

  // ask Claude once the user has finished (a pause in the middle of a
  // thought is joined with what follows)
  private async flush() {
    if (this.ended || this.talking || this.transcribing > 0) {
      this.refresh();
      return;
    }
    const text = this.heard.trim();
    this.heard = "";
    if (!text) {
      this.refresh();
      return;
    }
    this.turn++;
    this.caption(`u-${this.turn}`, "user", text);
    this.answering = true;
    this.spokenUpTo = 0;
    this.refresh();
    const ok = await this.events.ask(text);
    if (!ok && !this.ended) {
      this.answering = false;
      this.events.onError(i18n.t("voice-call.not-sent"));
      this.refresh();
    }
  }

  // feed gets the answer as it is written (markdown) and reads out each
  // finished sentence
  feed(content: string, done: boolean) {
    if (this.ended || !this.answering) return;
    const text = plainText(content);
    if (text) this.caption(`a-${this.turn}`, "ai", text);
    const { sentences, used } = splitSentences(
      text.slice(this.spokenUpTo),
      done,
    );
    this.spokenUpTo += used;
    sentences.forEach((s) => this.queue.push({ text: s }));
    if (done) this.answering = false;
    this.pump();
    this.refresh();
  }

  private fetchVoice(text: string, generation: number) {
    return axios
      .post(
        "/audio/speech",
        { input: text, voice: this.voice },
        { responseType: "arraybuffer" },
      )
      .then(async (res) => {
        const type = String(res.headers["content-type"] || "");
        if (type.includes("json")) {
          const body = JSON.parse(new TextDecoder().decode(res.data));
          throw new Error(
            body.error || i18n.t("voice-call.natural-unavailable"),
          );
        }
        this.spend(Number(res.headers["x-quota"]) || 0);
        if (generation !== this.generation || !this.ctx) return null;
        return await this.ctx.decodeAudioData(res.data as ArrayBuffer);
      })
      .catch((e) => {
        if (generation === this.generation && this.natural) {
          // fall back to the free voice for the rest of the call
          this.natural = false;
          this.events.onError(
            i18n.t("voice-call.fallback-device", {
              reason:
                e instanceof Error && e.message
                  ? e.message
                  : i18n.t("voice-call.natural-unavailable"),
            }),
          );
        }
        return null;
      });
  }

  // start fetching the natural voice of the next two sentences
  private prefetch(generation: number) {
    if (!this.natural) return;
    for (const item of this.queue.slice(0, 2))
      if (!item.audio) item.audio = this.fetchVoice(item.text, generation);
  }

  private async pump() {
    if (this.playing || this.queue.length === 0 || this.ended) return;
    this.playing = true;
    this.refresh();
    const generation = this.generation;
    while (this.queue.length > 0 && generation === this.generation) {
      this.prefetch(generation);
      const item = this.queue.shift()!;
      this.prefetch(generation);
      const buffer = item.audio ? await item.audio : null;
      if (generation !== this.generation || this.ended) return;
      if (buffer) await this.playBuffer(buffer);
      else await this.playDevice(item.text);
    }
    if (generation === this.generation) {
      this.playing = false;
      this.refresh();
    }
  }

  private playBuffer(buffer: AudioBuffer): Promise<void> {
    return new Promise((resolve) => {
      if (!this.ctx) return resolve();
      const node = this.ctx.createBufferSource();
      node.buffer = buffer;
      node.connect(this.ctx.destination);
      this.source = node;
      this.finishPiece = resolve;
      this.outLevel = 0.35;
      node.onended = () => {
        if (this.source === node) this.source = null;
        if (this.finishPiece === resolve) this.finishPiece = null;
        resolve();
      };
      node.start();
    });
  }

  private playDevice(text: string): Promise<void> {
    return new Promise((resolve) => {
      let done = false;
      const finish = () => {
        if (done) return;
        done = true;
        window.clearTimeout(timer);
        if (this.finishPiece === finish) this.finishPiece = null;
        resolve();
      };
      // some browsers never report the end of an utterance
      const timer = window.setTimeout(finish, 2500 + text.length * 300);
      this.finishPiece = finish;
      this.outLevel = 0.3;
      if (!speak(text, finish)) {
        if (!this.warnedVoice) {
          this.warnedVoice = true;
          this.events.onError(i18n.t("voice-call.no-device-voice"));
        }
        finish();
      }
    });
  }

  setMuted(muted: boolean) {
    this.muted = muted;
    if (muted) {
      this.talking = false;
      this.utterance = [];
      this.refresh();
    }
  }

  stop() {
    if (this.ended) return;
    this.interrupt();
    this.stopVoice();
    this.ended = true;
    active = false;
    this.state = "ended";
    this.events.onState("ended");
    this.node?.disconnect();
    this.stream?.getTracks().forEach((t) => t.stop());
    this.ctx?.close().catch(() => undefined);
  }
}
