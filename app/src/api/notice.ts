import axios from "axios";
import { getErrorMessage } from "@/utils/base.ts";

// Reminder emails (19.61): low balance and monthly card ending, only for
// accounts that topped up; each can be turned off.
export type NoticeSettings = { low: boolean; expiry: boolean };

export async function getNoticeSettings(): Promise<{
  status: boolean;
  error?: string;
  data?: NoticeSettings;
}> {
  try {
    const resp = await axios.get("/notice/settings");
    return resp.data;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}

export async function saveNoticeSettings(
  settings: NoticeSettings,
): Promise<{ status: boolean; error?: string }> {
  try {
    const resp = await axios.post("/notice/settings", settings);
    return resp.data;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}
