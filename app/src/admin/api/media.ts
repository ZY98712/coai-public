import axios from "axios";
import { CommonResponse } from "@/api/common.ts";
import { getErrorMessage } from "@/utils/base.ts";

// Pictures kept as files (19.79): the switch, where the pictures are, and
// moving those of old conversations out of the database.

export type MediaStats = {
  enabled: boolean;
  conversations: number;
  conversation_bytes: number;
  inline_conversations: number;
  inline_bytes: number;
  files: number;
  file_bytes: number;
  backup_rows: number;
  backup_bytes: number;
};

export type MigrateResult = {
  after: number;
  done: boolean;
  migrated: number;
  pictures: number;
  failed: number;
  bytes_from: number;
  bytes_to: number;
};

type Resp<T> = CommonResponse & { data?: T };

async function call<T>(
  method: "get" | "post",
  url: string,
  body?: unknown,
): Promise<Resp<T>> {
  try {
    const res =
      method === "get"
        ? await axios.get(url)
        : await axios.post(url, body ?? {});
    return res.data as Resp<T>;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}

export const getMediaStats = () => call<MediaStats>("get", "/admin/media");
export const setMediaFiles = (enabled: boolean) =>
  call<MediaStats>("post", "/admin/media/config", { enabled });
export const migrateMedia = (after: number) =>
  call<MigrateResult>("post", "/admin/media/migrate", { after });
export const deleteMediaBackup = () =>
  call<MediaStats>("post", "/admin/media/backup/delete");
