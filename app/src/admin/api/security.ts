import axios from "axios";
import { CommonResponse } from "@/api/common.ts";
import { getErrorMessage } from "@/utils/base.ts";

// The pages' security policy (19.77): off / report / enforce, and what the
// browsers reported.

export type CSPMode = "off" | "report" | "enforce";

export type CSPReport = {
  directive: string;
  blocked: string;
  page: string;
  source: string;
  sample: string;
  browsers?: string[]; // 19.102: which browsers sent it, e.g. "夸克 / 安卓"
  count: number;
  first: string;
  last: string;
};

export type SecurityState = {
  csp: CSPMode;
  reports: CSPReport[];
};

export async function getSecurity(): Promise<SecurityState | null> {
  try {
    const response = await axios.get(`/admin/security`);
    return response.data?.status
      ? { csp: response.data.csp, reports: response.data.reports ?? [] }
      : null;
  } catch {
    return null;
  }
}

export async function saveSecurity(form: {
  csp?: CSPMode;
  clear?: boolean;
}): Promise<CommonResponse & Partial<SecurityState>> {
  try {
    const response = await axios.post(`/admin/security`, form);
    return response.data;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}
