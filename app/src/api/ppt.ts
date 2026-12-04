import axios from "axios";
import { getErrorMessage } from "@/utils/base.ts";

// AI presentations (backend: package addition/ppt). The model writes the
// outline; the slides are laid out and the .pptx is built in the browser.

export type PptColumn = { heading: string; bullets: string[] };
export type PptStat = { value: string; label: string };
export type PptStep = { title: string; text: string };

export type PptSlide = {
  layout: "bullets" | "section" | "two_column" | "stats" | "quote" | "timeline";
  title: string;
  bullets?: string[];
  left?: PptColumn;
  right?: PptColumn;
  stats?: PptStat[];
  quote?: string;
  author?: string;
  steps?: PptStep[];
  notes?: string;
};

export type PptOutline = {
  title: string;
  subtitle: string;
  slides: PptSlide[];
  closing: string;
};

export type PptForm = {
  model: string;
  topic: string;
  pages: number;
  requirements: string;
};

export type PptResponse = {
  status: boolean;
  error?: string;
  data?: PptOutline;
  quota?: number;
};

export const pptMinPages = 3;
export const pptMaxPages = 30;

export async function generatePptOutline(form: PptForm): Promise<PptResponse> {
  try {
    const res = await axios.post("/ppt/outline", form, { timeout: 300000 });
    return res.data as PptResponse;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}

// Image, video and other non-chat models cannot write an outline.
export function isChatModel(id: string): boolean {
  return !/(image|dall-?e|imagen|imagine|sora|video|midjourney|flux|tts|whisper|embedding)/i.test(
    id,
  );
}

const storageKey = "ppt:last";

export type SavedPpt = { topic: string; outline: PptOutline; theme: string };

// The outline cost points, so keep the last one across page reloads.
export function loadSavedPpt(): SavedPpt | null {
  try {
    const raw = localStorage.getItem(storageKey);
    if (!raw) return null;
    const saved = JSON.parse(raw) as SavedPpt;
    return saved?.outline?.slides?.length ? saved : null;
  } catch {
    return null;
  }
}

export function savePpt(saved: SavedPpt) {
  try {
    localStorage.setItem(storageKey, JSON.stringify(saved));
  } catch {
    // storage full or unavailable: the outline is only kept on this page
  }
}
