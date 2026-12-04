import axios from "axios";
import { CommonResponse } from "@/api/common.ts";
import { getErrorMessage } from "@/utils/base.ts";

// The 线路状态 page (19.80): outcomes by model and line, and the line check.

export type HealthRow = {
  kind: "model" | "channel" | "probe";
  name: string;
  ok: number;
  fail: number;
  last_fail: string;
  top_errors: { message: string; count: number }[];
};

export type HourPoint = { hour: string; ok: number; fail: number };

export type HealthResponse = CommonResponse & {
  rows?: HealthRow[];
  series?: HourPoint[];
};

export type ProbeConfig = { enabled: boolean; interval: number };

export type ProbeResult = {
  channel: string;
  model: string;
  ok: boolean;
  latency_ms: number;
  at: string;
  error: string;
  fails: number;
};

export type ProbeState = CommonResponse & {
  config?: ProbeConfig;
  results?: ProbeResult[];
  last_run?: string;
  cost_24h?: number;
};

async function call<T>(
  method: "get" | "post",
  url: string,
  body?: unknown,
): Promise<T> {
  try {
    const res =
      method === "get"
        ? await axios.get(url)
        : await axios.post(url, body ?? {});
    return res.data as T;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) } as T;
  }
}

export const getHealth = (hours: number) =>
  call<HealthResponse>("get", `/admin/health?hours=${hours}`);
export const getProbe = () => call<ProbeState>("get", "/admin/probe");
export const saveProbe = (config: ProbeConfig) =>
  call<ProbeState>("post", "/admin/probe", config);
export const runProbe = () => call<ProbeState>("post", "/admin/probe/run");
