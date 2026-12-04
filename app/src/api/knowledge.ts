import axios from "axios";
import { CommonResponse } from "@/api/common.ts";
import { getErrorMessage } from "@/utils/base.ts";

// "我的知识库" (backend: manager/knowledge.go) and website voice input
// (manager/webmedia.go).

export type KnowledgeDoc = {
  id: number;
  name: string;
  chars: number;
  chunks: number;
  created_at: string;
  quota?: number; // points charged for indexing (add only)
};

export type KnowledgeList = {
  docs: KnowledgeDoc[];
  max_docs: number;
  max_chars: number;
};

export async function listKnowledge(): Promise<
  CommonResponse & { data?: KnowledgeList }
> {
  try {
    return (await axios.get("/knowledge/list")).data;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}

export async function addKnowledge(
  name: string,
  content: string,
): Promise<CommonResponse & { data?: KnowledgeDoc }> {
  try {
    return (
      await axios.post("/knowledge/add", { name, content }, { timeout: 300000 })
    ).data;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}

export async function deleteKnowledge(id: number): Promise<CommonResponse> {
  try {
    return (await axios.post("/knowledge/delete", { id })).data;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}

export async function transcribe(
  audio: Blob,
  filename: string,
): Promise<CommonResponse & { text?: string; quota?: number }> {
  const form = new FormData();
  form.append("file", audio, filename);
  try {
    // the site posts JSON by default: say multipart, or axios would turn
    // the form into JSON (the browser then adds the boundary)
    return (
      await axios.post("/audio/transcribe", form, {
        timeout: 120000,
        headers: { "Content-Type": "multipart/form-data" },
      })
    ).data;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}
