import axios from "axios";
import type { ConversationInstance } from "./types.tsx";
import { CommonResponse } from "@/api/common.ts";
import { getErrorMessage } from "@/utils/base.ts";
import { VirtualWebSearchRole, VirtualRolePrefix, Message } from "./types.tsx";
import { formatToolCallResult } from "@/api/plugin.ts";
import { apiEndpoint } from "@/conf/bootstrap.ts";

// getConversationPage: a page of the conversation list, newest first (the
// sidebar loads 100 at a time); with query, only names containing it.
export async function getConversationPage(
  offset: number,
  query?: string,
): Promise<{ data: ConversationInstance[]; more: boolean }> {
  try {
    const params = new URLSearchParams({ offset: String(offset) });
    if (query && query.trim()) params.set("q", query.trim());
    const resp = await axios.get(`/conversation/list?${params.toString()}`);
    return {
      data: (resp.data.status
        ? resp.data.data || []
        : []) as ConversationInstance[],
      more: !!resp.data.more,
    };
  } catch (e) {
    console.warn(e);
    return { data: [], more: false };
  }
}

// loadConversationOnce shares one request per conversation: hovering over a
// conversation starts loading it (prefetch), and the click then waits for
// the same request instead of starting another. Kept for 30 seconds; a
// failed request is not kept, so the next click tries again.
const loading = new Map<number, Promise<ConversationInstance>>();

export function loadConversationOnce(
  id: number,
): Promise<ConversationInstance> {
  let task = loading.get(id);
  if (!task) {
    task = loadConversation(id);
    loading.set(id, task);
    task.catch(() => loading.delete(id));
    window.setTimeout(() => loading.delete(id), 30000);
  }
  return task;
}

// Big pictures come as links to the site (/conversation/media/..., see
// manager/conversation/media.go): put the API address in front, so the
// browser loads them by themselves and the file blocks recognise them.
const mediaLink =
  /(^|[\s(])(\/conversation\/media\/\d+\/-?\d+\/[0-9a-f]{32}\.[0-9a-f]{32}\.[a-z0-9]+)/g;

function absoluteMedia(content: string): string {
  if (!content || !content.includes("/conversation/media/")) return content;
  const base = new URL(apiEndpoint, window.location.href).href.replace(
    /\/$/,
    "",
  );
  return content.replace(mediaLink, (_, before, path) => before + base + path);
}

// loadConversation throws when the conversation could not be loaded (the
// conversation is then not opened, instead of showing it empty).
export async function loadConversation(
  id: number,
): Promise<ConversationInstance> {
  const resp = await axios.get(`/conversation/load?id=${id}`);
  if (!resp.data.status) throw new Error(resp.data.message || "load failed");

  const conversation = resp.data.data as ConversationInstance;
  conversation.message?.forEach((m) => (m.content = absoluteMedia(m.content)));

  if (conversation.message && conversation.message.length > 0) {
    const processedMessages: Message[] = [];

    for (let i = 0; i < conversation.message.length; i++) {
      const currentMsg = conversation.message[i];

      if (currentMsg.role === VirtualWebSearchRole) {
        let nextMsgIndex = i + 1;
        while (
          nextMsgIndex < conversation.message.length &&
          conversation.message[nextMsgIndex].role.startsWith(VirtualRolePrefix)
        ) {
          nextMsgIndex++;
        }

        if (nextMsgIndex < conversation.message.length) {
          conversation.message[nextMsgIndex].search_query =
            currentMsg.search_query;
          conversation.message[nextMsgIndex].search_result =
            currentMsg.search_result;
          conversation.message[nextMsgIndex].search_index =
            currentMsg.search_index;
        }

        continue;
      }

      if (currentMsg.role === "assistant" && currentMsg.tool_calls) {
        processedMessages.push(currentMsg);
      } else if (currentMsg.role === "tool" && currentMsg.tool_call_id) {
        const toolCallId = currentMsg.tool_call_id;
        for (let j = processedMessages.length - 1; j >= 0; j--) {
          const prevMsg = processedMessages[j];
          if (prevMsg.role === "assistant" && prevMsg.tool_calls) {
            const toolCall = prevMsg.tool_calls.find(
              (tc) => tc.id === toolCallId,
            );
            if (toolCall) {
              try {
                const result = JSON.parse(currentMsg.content);
                if (result.error) {
                  toolCall.error = result.error;
                  toolCall.status = "error";
                } else {
                  const formattedResult = formatToolCallResult(
                    currentMsg.content,
                  );
                  toolCall.result = formattedResult;
                  toolCall.status = "success";
                }
              } catch {
                const formattedResult = formatToolCallResult(
                  currentMsg.content,
                );
                toolCall.result = formattedResult;
                toolCall.status = "success";
              }
            }
            break;
          }
        }
        processedMessages.push(currentMsg);
      } else {
        processedMessages.push(currentMsg);
      }
    }

    conversation.message = processedMessages;
  }

  return conversation;
}

export async function deleteConversation(id: number): Promise<boolean> {
  try {
    const resp = await axios.post(`/conversation/delete?id=${id}`);
    return resp.data.status;
  } catch (e) {
    console.warn(e);
    return false;
  }
}

export async function renameConversation(
  id: number,
  name: string,
): Promise<CommonResponse> {
  try {
    const resp = await axios.post("/conversation/rename", { id, name });
    return resp.data as CommonResponse;
  } catch (e) {
    console.warn(e);
    return { status: false, error: getErrorMessage(e) };
  }
}

export async function deleteAllConversations(): Promise<boolean> {
  try {
    const resp = await axios.post("/conversation/clean");
    return resp.data.status;
  } catch (e) {
    console.warn(e);
    return false;
  }
}

// pinConversation keeps a conversation first in the sidebar (19.80).
export async function pinConversation(
  id: number,
  pinned: boolean,
): Promise<CommonResponse> {
  try {
    const resp = await axios.post("/conversation/pin", { id, pinned });
    return resp.data as CommonResponse;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}

// exportConversation downloads a conversation as Markdown or Word (19.80).
export async function exportConversation(
  id: number,
  format: "md" | "docx",
): Promise<CommonResponse> {
  try {
    const res = await axios.get("/conversation/export", {
      params: { id, format },
      responseType: "blob",
    });
    const blob = res.data as Blob;
    if (blob.type.includes("json")) {
      const data = JSON.parse(await blob.text());
      return { status: false, error: data.message ?? data.error };
    }
    const disposition = String(res.headers["content-disposition"] ?? "");
    const encoded = /filename\*=UTF-8''([^;]+)/.exec(disposition)?.[1];
    const name = encoded
      ? decodeURIComponent(encoded)
      : `conversation.${format}`;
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
