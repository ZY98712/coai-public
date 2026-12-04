// Free read-aloud with the device's own voices: the browser's
// speechSynthesis, or Android's text-to-speech inside the CoAI Android app
// (its WebView has no speechSynthesis; app 1.0.2 adds the bridge). Nothing is
// sent to the server and nothing is charged.

type NativeSpeech = {
  speak: (text: string, lang: string) => void;
  stopSpeaking: () => void;
};

function native(): NativeSpeech | null {
  if (typeof window === "undefined") return null;
  const bridge = (window as any).CoAIAndroid;
  return bridge && typeof bridge.speak === "function" ? bridge : null;
}

let nativeSpeaking = false;
let nativeEnd: (() => void) | null = null;
if (typeof window !== "undefined") {
  // called by the Android app when it has finished reading
  (window as any).__coaiSpeechEnd = () => {
    nativeSpeaking = false;
    const done = nativeEnd;
    nativeEnd = null;
    done?.();
  };
}

export function canSpeak(): boolean {
  return (
    typeof window !== "undefined" &&
    (native() !== null || "speechSynthesis" in window)
  );
}

// plainText drops what should not be read: code, links, markdown marks,
// thinking, file blocks.
export function plainText(markdown: string): string {
  return markdown
    .replace(/<think>[\s\S]*?(<\/think>|$)/g, "")
    .replace(/```file\n\[\[(.*?)]]\n[\s\S]*?\n```/g, "")
    .replace(/```[\s\S]*?```/g, "（代码略）")
    .replace(/!\[[^\]]*]\([^)]*\)/g, "")
    .replace(/\[([^\]]*)]\([^)]*\)/g, "$1")
    .replace(/`([^`]*)`/g, "$1")
    .replace(/^#{1,6}\s+/gm, "")
    .replace(/^\s*[-*+]\s+/gm, "")
    .replace(/^\s*>\s?/gm, "")
    .replace(/[*_~|]+/g, "")
    .replace(/\n{2,}/g, "\n")
    .trim();
}

let speakingText = "";

export function isSpeaking(text: string): boolean {
  if (!canSpeak() || speakingText !== text) return false;
  return native() ? nativeSpeaking : window.speechSynthesis.speaking;
}

export function stopSpeaking() {
  if (!canSpeak()) return;
  speakingText = "";
  const bridge = native();
  if (bridge) {
    nativeEnd = null;
    nativeSpeaking = false;
    bridge.stopSpeaking();
    return;
  }
  window.speechSynthesis.cancel();
}

// speak reads the text in pieces (some browsers stop long utterances).
export function speak(text: string, onEnd?: () => void): boolean {
  if (!canSpeak()) return false;
  stopSpeaking();
  const content = plainText(text);
  if (!content) return false;
  speakingText = text;

  const chinese = /[一-鿿]/.test(content);
  const lang = chinese ? "zh-CN" : "en-US";

  const bridge = native();
  if (bridge) {
    nativeSpeaking = true;
    nativeEnd = () => {
      if (speakingText === text) speakingText = "";
      onEnd?.();
    };
    bridge.speak(content, lang);
    return true;
  }
  const voices = window.speechSynthesis.getVoices();
  const voice =
    voices.find(
      (v) => v.lang === lang && /Natural|Online|Neural/i.test(v.name),
    ) ||
    voices.find((v) => v.lang === lang) ||
    voices.find((v) => v.lang.startsWith(lang.slice(0, 2)));

  const pieces = content.match(/[^。！？!?.\n]+[。！？!?.\n]*/g) || [content];
  const parts: string[] = [];
  let current = "";
  for (const piece of pieces) {
    if ((current + piece).length > 180 && current) {
      parts.push(current);
      current = "";
    }
    current += piece;
  }
  if (current.trim()) parts.push(current);

  parts.forEach((part, i) => {
    const u = new SpeechSynthesisUtterance(part);
    u.lang = lang;
    if (voice) u.voice = voice;
    u.rate = 1.05;
    if (i === parts.length - 1)
      u.onend = () => {
        if (speakingText === text) speakingText = "";
        onEnd?.();
      };
    window.speechSynthesis.speak(u);
  });
  return true;
}
