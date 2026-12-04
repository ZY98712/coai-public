import axios from "axios";
import { getErrorMessage } from "@/utils/base.ts";
import { UsageRecord } from "@/api/usage.ts";

// Every account's usage for the admin "使用记录" page (19.78).

export type AdminUsageFilter = {
  user: string;
  model: string;
  source: "" | "web" | "api";
  from: string; // YYYY-MM-DD
  to: string;
};

export type AdminUsageRecord = UsageRecord & {
  user_id: number;
  username: string;
};

export type AdminUsageTotals = {
  count: number;
  quota: number;
  input_tokens: number;
  output_tokens: number;
  users: number;
};

export type AdminUsageResponse = {
  status: boolean;
  error?: string;
  data: AdminUsageRecord[];
  totals: AdminUsageTotals;
  page: number;
  page_size: number;
  models?: string[];
};

const emptyTotals: AdminUsageTotals = {
  count: 0,
  quota: 0,
  input_tokens: 0,
  output_tokens: 0,
  users: 0,
};

export async function listAdminUsage(
  filter: AdminUsageFilter,
  page: number,
  withModels = false,
): Promise<AdminUsageResponse> {
  try {
    const res = await axios.get("/admin/usage", {
      params: { ...filter, page, models: withModels ? 1 : undefined },
    });
    const data = res.data as AdminUsageResponse;
    return {
      ...data,
      data: data.data ?? [],
      totals: data.totals ?? emptyTotals,
    };
  } catch (e) {
    return {
      status: false,
      error: getErrorMessage(e),
      data: [],
      totals: emptyTotals,
      page,
      page_size: 50,
    };
  }
}

// exportAdminUsage downloads the rows of the filter as a CSV file.
export async function exportAdminUsage(
  filter: AdminUsageFilter,
): Promise<{ status: boolean; error?: string }> {
  try {
    const res = await axios.get("/admin/usage/export", {
      params: filter,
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
