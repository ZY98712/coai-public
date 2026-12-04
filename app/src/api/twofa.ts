import axios from "axios";
import { getErrorMessage } from "@/utils/base.ts";

// Two-step verification (19.61): authenticator-app codes; admins must use it.

export type TwoFactorStatus = {
  status: boolean;
  enabled: boolean;
  required: boolean; // admin accounts
  backups_left: number;
};

async function post<T>(path: string, body?: object): Promise<T> {
  try {
    const resp = await axios.post(path, body ?? {});
    return resp.data as T;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) } as T;
  }
}

export async function getTwoFactorStatus(): Promise<TwoFactorStatus | null> {
  try {
    const resp = await axios.get("/2fa/status");
    return resp.data?.status ? (resp.data as TwoFactorStatus) : null;
  } catch {
    return null;
  }
}

export const setupTwoFactor = () =>
  post<{ status: boolean; error?: string; secret?: string; uri?: string }>(
    "/2fa/setup",
  );

export const enableTwoFactor = (code: string) =>
  post<{
    status: boolean;
    error?: string;
    backup_codes?: string[];
    token?: string;
  }>("/2fa/enable", { code });

export const disableTwoFactor = (password: string, code: string) =>
  post<{ status: boolean; error?: string }>("/2fa/disable", { password, code });

export const loginTwoFactor = (ticket: string, code: string) =>
  post<{ status: boolean; error?: string; token?: string }>("/login/2fa", {
    ticket,
    code,
  });

export const resetUserTwoFactor = (id: number) =>
  post<{ status: boolean; error?: string; message?: string }>(
    "/admin/user/2fa-reset",
    { id },
  );
