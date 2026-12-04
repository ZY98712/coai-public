import axios from "axios";
import { getErrorMessage } from "@/utils/base.ts";
import { CommonResponse } from "@/api/common.ts";

// Privacy (19.58): the account's agreement to the current privacy policy,
// and self-service account deletion.

export async function getPrivacyStatus(): Promise<{
  status: boolean;
  agreed: boolean;
  version?: string;
}> {
  try {
    const resp = await axios.get(`/privacy/status`);
    return {
      status: !!resp.data?.status,
      agreed: !!resp.data?.agreed,
      version: resp.data?.version,
    };
  } catch {
    // unknown: do not block the page
    return { status: false, agreed: true };
  }
}

export async function agreePrivacy(): Promise<CommonResponse> {
  try {
    const resp = await axios.post(`/privacy/agree`, {
      terms: true,
      cross_border: true,
    });
    return resp.data as CommonResponse;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}

export async function deleteAccount(
  password: string,
  confirm: string,
): Promise<CommonResponse> {
  try {
    const resp = await axios.post(`/account/delete`, { password, confirm });
    return resp.data as CommonResponse;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}
