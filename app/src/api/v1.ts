import axios from "axios";
import { Model, Plan } from "@/api/types.tsx";
import { ChargeProps, nonBilling } from "@/admin/charge.ts";
import { getErrorMessage } from "@/utils/base.ts";

type v1Options = {
  endpoint?: string;
};

type v1Models = {
  object: string;
  data: v1ModelItem[];
};

type v1ModelItem =
  | string
  | {
      id: string;
      object: string;
      created: number;
      owned_by: string;
    };

type v1Resp<T> = {
  data: T;
  status: boolean;
  error?: string;
};

export type v1ApiKey = {
  id: number;
  user_id?: number;
  name: string;
  expired_at: string;
  quota: number;
  used_quota: number;
  infinite_quota: boolean;
  ip_whitelist: string;
  model_whitelist: string;
  token_group?: string;
  group_id?: string;
  api_key?: string;
  disabled: boolean;
  rate_limit?: number;
  // 0 no memory, 1 the account memory, 2 this key's own memory
  memory_mode?: number;
  // append "本次扣费 … 点" to chat replies (for chat apps)
  billing_note?: boolean;
  // plain chat requests bring passages of "我的知识库"
  knowledge?: boolean;
  expired?: boolean;
  created_at?: string;
  last_used_at?: string;
};

// fired when a key is created outside the key list (the setup wizard's
// "generate key", 19.110) so the list reloads
export const KeysChangedEvent = "coai-keys-changed";

export const initialApiKey: v1ApiKey = {
  id: -1,
  name: "",
  expired_at: "1970-01-01 00:00:00",
  quota: 100.0,
  used_quota: 0,
  infinite_quota: false,
  ip_whitelist: "",
  model_whitelist: "",
  token_group: "default",
  disabled: false,
  rate_limit: 0,
  memory_mode: 0,
  billing_note: false,
  knowledge: false,
};

export function getModelName(id: string): string {
  // replace all `-` to ` ` except first `-` keep it
  let begin = true;

  return id
    .replace(/-/g, (l) => {
      if (begin) {
        begin = false;
        return l;
      }
      return " ";
    })
    .replace(/\b\w/g, (l) => l.toUpperCase())
    .replace(/Gpt/g, "GPT")
    .replace(/Tts/g, "TTS")
    .replace(/Dall-E/g, "DALL-E")
    .replace(/Dalle/g, "DALLE")
    .replace(/Glm/g, "GLM")
    .trim();
}

export function getV1Path(path: string, options?: v1Options): string {
  let endpoint = options && options.endpoint ? options.endpoint : "";
  if (endpoint.endsWith("/")) endpoint = endpoint.slice(0, -1);

  return endpoint + path;
}

// v1Get reads a /v1 path. Another site's address (syncing from it in the
// admin panel) is read without this site's login: axios sends the admin's
// token with every request, and it must not reach someone else's server.
async function v1Get(
  path: string,
  options?: v1Options,
  secret?: string,
): Promise<{ data: any }> {
  const url = getV1Path(path, options);
  if (!options?.endpoint) {
    return axios.get(
      url,
      secret ? { headers: { Authorization: `Bearer ${secret}` } } : undefined,
    );
  }
  const headers: Record<string, string> = { Accept: "application/json" };
  if (secret) headers["Authorization"] = `Bearer ${secret}`;
  const res = await fetch(url, { headers, credentials: "omit" });
  if (!res.ok) throw new Error(`HTTP ${res.status}`);
  return { data: await res.json() };
}

export async function getApiModels(
  secret?: string,
  options?: v1Options,
): Promise<v1Resp<string[]>> {
  try {
    const res = await v1Get("/v1/models", options, secret);

    const data = res.data as v1Models;

    // if data.data is an array of strings, we can just return it

    const models = data.data
      ? data.data.map((model) => (typeof model === "string" ? model : model.id))
      : [];

    return models.length > 0
      ? { status: true, data: models }
      : { status: false, data: [], error: "No models found" };
  } catch (e) {
    console.warn(e);
    return { status: false, data: [], error: getErrorMessage(e) };
  }
}

export async function getApiPlans(options?: v1Options): Promise<Plan[]> {
  try {
    const res = await v1Get("/v1/plans", options);
    const plans = res.data as Plan[];
    return plans.filter((plan: Plan) => plan.level !== 0);
  } catch (e) {
    console.warn(e);
    return [];
  }
}

export async function getApiMarket(options?: v1Options): Promise<Model[]> {
  try {
    const res = await v1Get("/v1/market", options);
    return (res.data || []) as Model[];
  } catch (e) {
    console.warn(e);
    return [];
  }
}

export async function getFilledApiMarket(
  secret?: string,
  options?: v1Options,
): Promise<Model[]> {
  const data = await getApiMarket(options);
  if (data.length > 0) return data;

  const resp = await getApiModels(secret, options);
  if (!resp.status) return [];

  // without a market, only chat models are offered: voice calls, speech,
  // read-aloud and embedding models have their own buttons or are API-only
  return resp.data
    .filter((id) => !/realtime|transcribe|tts|whisper|embedding/i.test(id))
    .map((id) => ({
      id,
      default: true,
      name: getModelName(id),
      tag: [],
      avatar: "",
      description: id,
      free: false,
      auth: true,
      high_context: false,
      price: {
        type: nonBilling,
        anonymous: false,
        models: [id],
        input: 0,
        output: 0,
      },
    }));
}

export async function bindMarket(options?: v1Options): Promise<Model[]> {
  const market = await getFilledApiMarket(undefined, options);
  const charge = await getApiCharge(options);

  market.forEach((item: Model) => {
    const instance = charge.find((i: ChargeProps) =>
      i.models.includes(item.id),
    );
    if (!instance) return;

    item.free = instance.type === nonBilling;
    item.auth = !item.free || !instance.anonymous;
    item.price = { ...instance };
  });

  return market;
}

export async function getApiCharge(
  options?: v1Options,
): Promise<ChargeProps[]> {
  try {
    const res = await v1Get("/v1/charge", options);
    return res.data as ChargeProps[];
  } catch (e) {
    console.warn(e);
    return [];
  }
}

export async function listApiKey(
  options?: v1Options,
): Promise<v1Resp<v1ApiKey[]>> {
  try {
    const res = await axios.get(getV1Path("/v1/list_keys", options));
    return res.data as v1Resp<v1ApiKey[]>;
  } catch (e) {
    console.warn(e);
    return { status: false, data: [], error: getErrorMessage(e) };
  }
}

export async function updateApiKey(
  data: v1ApiKey,
  options?: v1Options,
): Promise<v1Resp<v1ApiKey>> {
  try {
    const res = await axios.post(getV1Path("/v1/update_key", options), data);
    return res.data as v1Resp<v1ApiKey>;
  } catch (e) {
    console.warn(e);
    return { status: false, data: initialApiKey, error: getErrorMessage(e) };
  }
}

export async function deleteApiKey(
  id: number,
  options?: v1Options,
): Promise<v1Resp<v1ApiKey>> {
  try {
    const res = await axios.post(getV1Path(`/v1/delete_key?id=${id}`, options));
    return res.data as v1Resp<v1ApiKey>;
  } catch (e) {
    console.warn(e);
    return { status: false, data: initialApiKey, error: getErrorMessage(e) };
  }
}
