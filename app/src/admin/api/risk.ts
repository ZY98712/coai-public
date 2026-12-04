import axios from "axios";
import { useEffect, useState } from "react";
import { getErrorMessage } from "@/utils/base.ts";
import { CommonResponse } from "@/api/common.ts";

// Risk control (19.57): alerts about accounts that look abused or abusive,
// and the numbers that raise them (admin panel → 风控).

export type RiskAlert = {
  id: number;
  kind: string; // spend | key_ips | suspended | pay_fail | refunds
  kind_name: string;
  user_id: number;
  username: string;
  banned: boolean;
  detail: string;
  seen: boolean;
  created_at: string;
};

export type RiskAlertsResponse = {
  status: boolean;
  error?: string;
  data: RiskAlert[];
  total: number;
  page: number;
  page_size: number;
};

export type RiskConfig = {
  register_gift_per_ip: number;
  spend_alert_points: number;
  key_ip_alert: number;
  suspend_blocks: number;
  alert_mail: boolean;
  blocked_email_domains: string[];
  // anti-jailbreak on API requests (19.97)
  jailbreak_check: boolean;
  jailbreak_strikes: number;
  jailbreak_words: string[];
  key_request_alert: number;
  // distillation watch (19.100)
  distill_alert: number;
  template_alert: number;
};

export async function getRiskAlerts(
  page: number,
  unseen: boolean,
): Promise<RiskAlertsResponse> {
  try {
    const response = await axios.get(
      `/admin/risk/alerts?page=${page}${unseen ? "&unseen=1" : ""}`,
    );
    return response.data as RiskAlertsResponse;
  } catch (e) {
    return {
      status: false,
      error: getErrorMessage(e),
      data: [],
      total: 0,
      page,
      page_size: 20,
    };
  }
}

export async function getRiskUnseen(): Promise<number> {
  try {
    const response = await axios.get(`/admin/risk/unseen`);
    return response.data?.count ?? 0;
  } catch {
    return 0;
  }
}

// riskChanged tells the red dot to count again (an alert was marked seen).
export const riskChangedEvent = "risk-alerts-changed";

export async function markRiskSeen(id: number): Promise<CommonResponse> {
  try {
    const response = await axios.post(`/admin/risk/seen`, { id });
    window.dispatchEvent(new Event(riskChangedEvent));
    return response.data as CommonResponse;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}

export async function getRiskConfig(): Promise<RiskConfig | null> {
  try {
    const response = await axios.get(`/admin/risk/config`);
    return response.data?.status ? (response.data.data as RiskConfig) : null;
  } catch {
    return null;
  }
}

export async function saveRiskConfig(
  config: RiskConfig,
): Promise<CommonResponse> {
  try {
    const response = await axios.post(`/admin/risk/config`, config);
    return response.data as CommonResponse;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}

// useRiskUnseen is the number on the red dot: counted when the page opens,
// every 2 minutes, and when an alert is marked seen.
export function useRiskUnseen(admin: boolean): number {
  const [count, setCount] = useState(0);
  useEffect(() => {
    if (!admin) {
      setCount(0);
      return;
    }
    let alive = true;
    const update = () =>
      getRiskUnseen().then((n) => {
        if (alive) setCount(n);
      });
    update();
    const timer = window.setInterval(update, 120 * 1000);
    window.addEventListener(riskChangedEvent, update);
    return () => {
      alive = false;
      window.clearInterval(timer);
      window.removeEventListener(riskChangedEvent, update);
    };
  }, [admin]);
  return count;
}
