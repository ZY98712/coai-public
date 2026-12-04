import { isVideoModel } from "@/conf/video.ts";

// Image models answer every message with a picture: the message is the
// drawing prompt, and images already in the conversation are edited. The
// names follow the backend's image model list (globals.OpenAIDalleModels,
// Google Imagen, Midjourney).
export function isImageModel(model: string): boolean {
  if (/gpt-4-dalle/i.test(model)) return false;
  return /dall-e|gpt-image|chatgpt-image|grok-imagine-image|imagen|midjourney/i.test(
    model,
  );
}

// Models that make pictures or videos instead of text answers.
export function isGenerationModel(model: string): boolean {
  return isImageModel(model) || isVideoModel(model);
}

// The last text model the user picked, offered as the way back from an
// image or video model.
export const lastChatModelKey = "last_chat_model";
