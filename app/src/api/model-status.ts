import axios from "axios";
import { useEffect, useSyncExternalStore } from "react";
import { Model } from "@/api/types.tsx";
import { modelKind, modelVendor } from "@/conf/vendor.ts";

// Models failing most of their requests in the last 10 minutes (19.61):
// "down" (most fail) or "unstable" (many fail). Read once a minute while a
// page shows the model picker.
export type ModelHealth = "down" | "unstable";
export type ModelHealthMap = Record<string, ModelHealth>;

let current: ModelHealthMap = {};
let currentKey = "{}";
const listeners = new Set<() => void>();
let users = 0;
let timer: number | undefined;

async function refresh() {
  try {
    const resp = await axios.get("/models/status");
    if (!resp.data?.status) return;
    const data: ModelHealthMap = resp.data.data ?? {};
    const key = JSON.stringify(data);
    if (key === currentKey) return;
    current = data;
    currentKey = key;
    listeners.forEach((listener) => listener());
  } catch {
    // keep the last state; the next minute tries again
  }
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

export function useModelStatus(): ModelHealthMap {
  useEffect(() => {
    users++;
    if (users === 1) {
      void refresh();
      timer = window.setInterval(() => {
        if (document.visibilityState === "visible") void refresh();
      }, 60_000);
    }
    return () => {
      users--;
      if (users === 0 && timer !== undefined) {
        window.clearInterval(timer);
        timer = undefined;
      }
    };
  }, []);
  return useSyncExternalStore(subscribe, () => current);
}

// suggestModel: a working model to use instead of a failing one — the same
// company and kind first (chat for chat, pictures for pictures), then the
// same kind from another company, in market order. "" when none.
export function suggestModel(
  models: Model[],
  failing: string,
  status: ModelHealthMap,
): string {
  const from = models.find((m) => m.id === failing);
  if (!from) return "";
  const kind = modelKind(from);
  const vendor = modelVendor(from).key;
  const healthy = models.filter(
    (m) => m.id !== failing && !status[m.id] && modelKind(m) === kind,
  );
  const same = healthy.find((m) => modelVendor(m).key === vendor);
  return (same ?? healthy[0])?.id ?? "";
}
