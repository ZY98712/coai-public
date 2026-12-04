import axios from "axios";
import { CommonResponse } from "@/api/common.ts";
import { getErrorMessage } from "@/utils/base.ts";

// Memory notes the AI follows in every chat (backend: package memory).
// Scope 0 is the account memory; a key id is that key's own memory.

export type MemoryNote = {
  id: number;
  content: string;
  created_at: string;
  source?: string; // "auto": saved by automatic memory
};

export type MemorySettings = {
  enabled: boolean;
  main_key: boolean;
  notice_seen: boolean;
  auto: boolean; // automatic notes (site pays)
  recall: boolean; // related earlier conversations (billed to the user)
};

export type MemoryKey = {
  id: number;
  name: string;
  mode: number;
};

export type MemoryInfo = {
  settings: MemorySettings;
  site_enabled: boolean;
  site_auto?: boolean;
  site_recall?: boolean;
  scope: number;
  notes: MemoryNote[];
  keys: MemoryKey[];
  max_notes: number;
  max_length: number;
};

export type MemoryConfig = {
  disabled: boolean;
  excluded_models: string[];
  auto_off?: boolean;
  summary_off?: boolean;
  recall_off?: boolean;
  model?: string;
};

// key memory modes (api_token.memory_mode)
export const keyMemoryOff = 0;
export const keyMemoryAccount = 1;
export const keyMemoryOwn = 2;

async function get<T>(url: string, params?: object): Promise<T> {
  try {
    const res = await axios.get(url, { params });
    return res.data as T;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) } as T;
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

export const getMemoryInfo = (scope: number = 0) =>
  get<CommonResponse & { data?: MemoryInfo }>("/memory/info", { scope });

export const addMemory = (scope: number, content: string) =>
  post<CommonResponse & { data?: MemoryNote }>("/memory/add", {
    scope,
    content,
  });

export const updateMemory = (id: number, content: string) =>
  post<CommonResponse>("/memory/update", { id, content });

export const deleteMemory = (id: number) =>
  post<CommonResponse>("/memory/delete", { id });

export const clearMemory = (scope: number) =>
  post<CommonResponse>("/memory/clear", { scope });

export const setMemorySettings = (settings: Partial<MemorySettings>) =>
  post<CommonResponse & { data?: MemorySettings }>(
    "/memory/settings",
    settings,
  );

export const getMemoryConfig = () =>
  get<CommonResponse & { data?: MemoryConfig }>("/admin/memory/config");

export const setMemoryConfig = (config: MemoryConfig) =>
  post<CommonResponse>("/admin/memory/config", config);
