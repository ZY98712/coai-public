import axios from "axios";
import { getErrorMessage } from "@/utils/base.ts";

export type UsageRecord = {
  id: number;
  token_id: number;
  token_name: string;
  agent: string;
  model: string;
  input_tokens: number;
  output_tokens: number;
  cache_read_tokens: number;
  cache_write_tokens: number;
  quota: number;
  usage_source: string;
  subscription: boolean;
  created_at: string;
  upstream_id?: string; // the provider's id for the answer (19.104)
  upstream_model?: string; // the model the provider says answered
};

export type UsageKeySummary = {
  token_id: number;
  token_name: string;
  count: number;
  quota: number;
  today_quota: number;
};

export type UsageSummary = {
  today_quota: number;
  today_count: number;
  week_quota: number;
  month_quota: number;
  month_count: number;
  keys: UsageKeySummary[];
};

export type UsageListResponse = {
  status: boolean;
  error?: string;
  data: UsageRecord[];
  total: number;
  page: number;
  page_size: number;
};

export type UsageSummaryResponse = {
  status: boolean;
  error?: string;
  data?: UsageSummary;
};

// token: "all", "0" (website and main API key) or a sub-key id.
export async function listUsage(
  token: string,
  page: number,
): Promise<UsageListResponse> {
  try {
    const res = await axios.get("/v1/usage", {
      params: { token, page },
    });
    return res.data as UsageListResponse;
  } catch (e) {
    return {
      status: false,
      error: getErrorMessage(e),
      data: [],
      total: 0,
      page: 0,
      page_size: 50,
    };
  }
}

export async function getUsageSummary(): Promise<UsageSummaryResponse> {
  try {
    const res = await axios.get("/v1/usage/summary");
    return res.data as UsageSummaryResponse;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}

// exportUsage downloads the usage rows of the last `days` days as a CSV
// file (19.61). token: "all", "0" or a sub-key id.
export async function exportUsage(
  token: string,
  days: number,
): Promise<{ status: boolean; error?: string }> {
  try {
    const res = await axios.get("/v1/usage/export", {
      params: { token, days },
      responseType: "blob",
    });
    const blob = res.data as Blob;
    if (blob.type.includes("json")) {
      const data = JSON.parse(await blob.text());
      return { status: false, error: data.error ?? data.message };
    }
    const disposition = String(res.headers["content-disposition"] ?? "");
    const name = /filename="([^"]+)"/.exec(disposition)?.[1] ?? "usage.csv";
    const url = URL.createObjectURL(blob);
    const link = document.createElement("a");
    link.href = url;
    link.download = name;
    document.body.appendChild(link);
    link.click();
    link.remove();
    setTimeout(() => URL.revokeObjectURL(url), 10_000);
    return { status: true };
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}
