import axios from "axios";
import { getErrorMessage } from "@/utils/base.ts";

// Backup lines for Claude (19.64): on by default; when off, a failing Claude
// request is not answered by Amazon Bedrock or Google Vertex AI.
export async function getBackupRoute(): Promise<{
  status: boolean;
  backup?: boolean;
  error?: string;
}> {
  try {
    const resp = await axios.get("/route/settings");
    return resp.data;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}

export async function saveBackupRoute(
  backup: boolean,
): Promise<{ status: boolean; error?: string }> {
  try {
    const resp = await axios.post("/route/settings", { backup });
    return resp.data;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}
