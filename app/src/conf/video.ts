// Video generation options (xAI Grok Imagine video). Kept per browser and
// sent with each chat message to a video model.

export type VideoOptions = {
  seconds: number;
  resolution: string;
  aspect: string;
};

export const defaultVideoOptions: VideoOptions = {
  seconds: 6,
  resolution: "720p",
  aspect: "16:9",
};

export const videoSecondsChoices = [4, 6, 8, 10, 15];
export const videoAspectChoices = ["16:9", "9:16", "1:1", "4:3", "3:4"];

export function isVideoModel(model: string): boolean {
  return /grok-imagine-video/i.test(model);
}

// The original grok-imagine-video goes up to 720p; the 1.5 models to 1080p.
export function videoResolutions(model: string): string[] {
  return /1\.5/.test(model) ? ["480p", "720p", "1080p"] : ["480p", "720p"];
}

// xAI charges more for higher resolutions. The admin's per-second price is
// the 720p price; these factors scale it (same table as the backend's
// utils/video_price.go), e.g. 1.5-lite costs $0.02 / $0.03 / $0.14 a second
// at 480p / 720p / 1080p.
const resolutionFactors: Record<string, Record<string, number>> = {
  "grok-imagine-video-1.5-lite": { "480p": 2 / 3, "720p": 1, "1080p": 14 / 3 },
  "grok-imagine-video-1.5": { "480p": 8 / 14, "720p": 1, "1080p": 25 / 14 },
  "grok-imagine-video": { "480p": 5 / 7, "720p": 1 },
};

function videoFamily(model: string): string {
  if (/1\.5-lite/i.test(model)) return "grok-imagine-video-1.5-lite";
  if (/1\.5/.test(model)) return "grok-imagine-video-1.5";
  return "grok-imagine-video";
}

export function videoResolutionFactor(model: string, resolution: string) {
  return resolutionFactors[videoFamily(model)][resolution] ?? 1;
}

const storageKey = "video:options";

export function loadVideoOptions(): VideoOptions {
  try {
    const saved = JSON.parse(localStorage.getItem(storageKey) || "{}");
    return { ...defaultVideoOptions, ...saved };
  } catch {
    return { ...defaultVideoOptions };
  }
}

export function saveVideoOptions(options: VideoOptions) {
  try {
    localStorage.setItem(storageKey, JSON.stringify(options));
  } catch {
    // storage unavailable: the options last for this page only
  }
}

// videoRequestFields are the fields sent with a chat message to a video
// model; resolutions a model does not offer fall back to 720p.
export function videoRequestFields(model: string) {
  if (!isVideoModel(model)) return {};
  const o = loadVideoOptions();
  const resolution = videoResolutions(model).includes(o.resolution)
    ? o.resolution
    : "720p";
  return {
    video_seconds: o.seconds,
    video_resolution: resolution,
    video_aspect_ratio: o.aspect,
  };
}
