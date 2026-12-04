import axios from "axios";
import { CommonResponse } from "@/api/common.ts";
import { getErrorMessage } from "@/utils/base.ts";

// Account-level saving switches (backend: package saving). The chat page's
// own saving settings (thinking strength, saving mode) are in the settings
// dialog and travel with each message.
export type SavingSettings = {
  long_cache: boolean;
};

export async function getSavingSettings(): Promise<
  CommonResponse & { data?: SavingSettings }
> {
  try {
    return (await axios.get("/saving/settings")).data;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}

export async function setSavingSettings(
  settings: Partial<SavingSettings>,
): Promise<CommonResponse & { data?: SavingSettings }> {
  try {
    return (await axios.post("/saving/settings", settings)).data;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}
