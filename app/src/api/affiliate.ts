import axios from "axios";
import { CommonResponse } from "@/api/common.ts";
import { getErrorMessage } from "@/utils/base.ts";

// Referral program and agents (backend: package affiliate). Amounts are in
// fen (0.01 yuan) unless noted.

const inviteStorageKey = "invite_code";

// captureInviteCode remembers ?aff=CODE from any page so that it is sent
// when the visitor registers.
export function captureInviteCode() {
  try {
    const code = new URLSearchParams(window.location.search).get("aff");
    if (code && /^[a-z0-9]{4,16}$/i.test(code.trim())) {
      localStorage.setItem(inviteStorageKey, code.trim().toLowerCase());
    }
  } catch {
    // storage unavailable: the invite simply is not remembered
  }
}

export function getInviteCode(): string {
  try {
    return localStorage.getItem(inviteStorageKey) ?? "";
  } catch {
    return "";
  }
}

export function inviteLink(code: string): string {
  return `${window.location.origin}/register?aff=${code}`;
}

export type AffiliateInfo = {
  enabled: boolean;
  invite_code: string;
  bound: boolean;
  referrals: number;
  balance: number;
  total: number;
  converted: number;
  withdrawn: number;
  pending: number;
  maturing?: number; // rebates of the last 7 days, not usable yet
  commission_rate: number;
  withdraw_enabled: boolean;
  min_withdraw: number;
  allow_existing_bind: boolean;
  plan_commission_rate?: number; // rebate on monthly card orders
};

export type Commission = {
  invitee: string;
  paid: number;
  commission: number;
  created_at: string;
};

export type Withdrawal = {
  id: number;
  user_id?: number;
  username?: string;
  amount: number;
  account: string;
  state: "pending" | "paid" | "rejected";
  note: string;
  created_at: string;
  processed_at: string;
};

export type ListResponse<T> = CommonResponse & {
  data: T[];
  total: number;
  page_size: number;
};

async function get<T>(url: string, params?: object): Promise<T> {
  try {
    const res = await axios.get(url, { params });
    return res.data as T;
  } catch (e) {
    return { status: false, error: getErrorMessage(e), data: [] } as T;
  }
}

async function post<T>(url: string, body: object): Promise<T> {
  try {
    const res = await axios.post(url, body);
    return res.data as T;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) } as T;
  }
}

export const getAffiliateInfo = () =>
  get<CommonResponse & { data?: AffiliateInfo }>("/affiliate/info");

export const getCommissions = (page: number) =>
  get<ListResponse<Commission>>("/affiliate/records", {
    type: "commission",
    page,
  });

export const getMyWithdrawals = (page: number) =>
  get<ListResponse<Withdrawal>>("/affiliate/records", {
    type: "withdrawal",
    page,
  });

export const bindInviteCode = (code: string) =>
  post<CommonResponse>("/affiliate/bind", { code });

// amount in yuan, at most two decimals
export const convertRebate = (amount: string) =>
  post<CommonResponse & { points?: number }>("/affiliate/convert", { amount });

export const requestWithdraw = (amount: string, account: string) =>
  post<CommonResponse>("/affiliate/withdraw", { amount, account });

export type AgentInfo = {
  is_agent: boolean;
  enabled?: boolean;
  discount?: number;
  max_codes?: number;
  min_quota?: number;
  max_quota?: number;
  locked_points?: number; // left on a monthly card, can't buy codes
};

export type AgentCode = {
  code: string;
  quota: number;
  cost: number;
  used: boolean;
  created_at: string;
};

export const getAgentInfo = () =>
  get<CommonResponse & { data?: AgentInfo }>("/agent/info");

export const generateAgentCodes = (count: number, quota: number) =>
  post<CommonResponse & { data?: string[]; cost?: number }>("/agent/generate", {
    count,
    quota,
  });

export const getAgentCodes = (state: string, page: number) =>
  get<ListResponse<AgentCode>>("/agent/codes", { state, page });

// Admin

export type AffiliateConfig = {
  enabled: boolean;
  commission_rate: number;
  withdraw_enabled: boolean;
  min_withdraw: number; // yuan
  allow_existing_bind: boolean;
  plan_commission_rate?: number;
};

export type AgentProfile = {
  user_id: number;
  username: string;
  discount: number;
  enabled: boolean;
  note: string;
  created_at: string;
  codes: number;
  used_codes: number;
  spent: number;
};

export const getAffiliateConfig = () =>
  get<CommonResponse & { data?: AffiliateConfig }>("/admin/affiliate/config");

export const updateAffiliateConfig = (conf: AffiliateConfig) =>
  post<CommonResponse>("/admin/affiliate/config", conf);

export const getWithdrawals = (state: string, page: number) =>
  get<ListResponse<Withdrawal>>("/admin/affiliate/withdrawals", {
    state,
    page,
  });

export const processWithdrawal = (
  id: number,
  action: "paid" | "reject",
  note: string,
) => post<CommonResponse>("/admin/affiliate/withdrawal", { id, action, note });

export const getAgents = () =>
  get<CommonResponse & { data?: AgentProfile[] }>("/admin/agent/list");

export const saveAgent = (
  username: string,
  discount: number,
  enabled: boolean,
  note: string,
) =>
  post<CommonResponse>("/admin/agent/save", {
    username,
    discount,
    enabled,
    note,
  });

export function yuan(fen: number): string {
  return (fen / 100).toFixed(2);
}

// money shows fen as "¥3.00", or "-¥3.00" for a reversed rebate.
export function money(fen: number): string {
  return fen < 0 ? `-¥${yuan(-fen)}` : `¥${yuan(fen)}`;
}
