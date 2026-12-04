import axios from "axios";
import { getErrorMessage } from "@/utils/base.ts";

// Auto-delete of old conversations (19.105): days 0 = off; since is when
// the setting was last changed (counting starts then).

export type RetentionState = {
  status: boolean;
  days?: number;
  since?: string;
  error?: string;
};

export async function getRetention(): Promise<RetentionState> {
  try {
    return (await axios.get("/conversation/retention")).data as RetentionState;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}

export async function saveRetention(days: number): Promise<RetentionState> {
  try {
    return (await axios.post("/conversation/retention", { days }))
      .data as RetentionState;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}
