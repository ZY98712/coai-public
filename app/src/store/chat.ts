import { videoRequestFields } from "@/conf/video.ts";
import { isGenerationModel, lastChatModelKey } from "@/conf/generation.ts";
import { AUTO_MODEL } from "@/conf/model.ts";
import { createSlice } from "@reduxjs/toolkit";
import {
  AssistantRole,
  ConversationInstance,
  Model,
  UserRole,
} from "@/api/types.tsx";
import { Message } from "@/api/types.tsx";
import { AppDispatch, RootState } from "./index.ts";
import {
  getArrayMemory,
  getBooleanMemory,
  getMemory,
  setArrayMemory,
  setMemory,
  setNumberMemory,
} from "@/utils/memory.ts";
import {
  getOfflineModels,
  loadPreferenceModels,
  setOfflineModels,
} from "@/conf/storage.ts";
import {
  deleteConversation as doDeleteConversation,
  deleteAllConversations as doDeleteAllConversations,
  renameConversation as doRenameConversation,
  loadConversation,
  loadConversationOnce,
  getConversationPage,
} from "@/api/history.ts";
import { CustomMask, Mask } from "@/masks/types.ts";
import { listMasks } from "@/api/mask.ts";
import { useDispatch, useSelector } from "react-redux";
import { useMemo } from "react";
import { ConnectionStack, StreamMessage } from "@/api/connection.ts";
import { useTranslation } from "react-i18next";
import {
  contextSelector,
  frequencyPenaltySelector,
  historySelector,
  presencePenaltySelector,
  repetitionPenaltySelector,
  slimSelector,
  knowledgeSelector,
  autoModelsSelector,
  effortSelector,
  temperatureSelector,
  customSamplingSelector,
  topKSelector,
  topPSelector,
} from "@/store/settings.ts";

export type ConversationSerialized = {
  model?: string;
  messages: Message[];
};

export type ConnectionEvent = {
  id: number;
  event: string;
  index?: number;
  message?: string;
};

type initialStateType = {
  history: ConversationInstance[];
  historyMore: boolean; // older conversations not loaded yet (19.60)
  conversations: Record<number, ConversationSerialized>;
  model: string;
  web: boolean;
  current: number;
  model_list: string[];
  market: boolean;
  mask_item: Mask | null;
  custom_masks: CustomMask[];
  support_models: Model[];
  // incognito (19.105): the new chat is not saved and stays out of the
  // sidebar; it is gone after a reload
  incognito: boolean;
};

const defaultConversation: ConversationSerialized = { messages: [] };

export function inModel(supportModels: Model[], model: string): boolean {
  return (
    model.length > 0 &&
    supportModels.filter((item: Model) => item.id === model).length > 0
  );
}

// inChoice: a model the selector may hold (a market model or "auto").
function inChoice(supportModels: Model[], model: string): boolean {
  return model === AUTO_MODEL || inModel(supportModels, model);
}

export function getModel(
  supportModels: Model[],
  model: string | undefined | null,
): string {
  if (supportModels.length === 0) return "";
  return model && inChoice(supportModels, model) ? model : supportModels[0].id;
}

export function getModelList(
  supportModels: Model[],
  models: string[],
  select: string,
): string[] {
  const list = models.filter((item) => inModel(supportModels, item));
  const selection = getModel(supportModels, select);
  if (selection && !list.includes(selection)) list.push(selection);
  return list;
}

// The model chosen in each conversation, kept in this browser (19.79): a
// conversation opened again (by a click or after a reload, which reopens the
// last one) used to take the model of its last message, so a model switched
// to just before reloading was lost (an image conversation came back on the
// image model).
const conversationModelsKey = "conversation_models";
const conversationModelsKept = 100;

function readConversationModels(): [string, string][] {
  try {
    const list = JSON.parse(
      localStorage.getItem(conversationModelsKey) || "[]",
    );
    return Array.isArray(list) ? list : [];
  } catch {
    return [];
  }
}

function rememberedConversationModel(id: number): string {
  const entry = readConversationModels().find(([key]) => key === String(id));
  return entry ? entry[1] : "";
}

function rememberConversationModel(id: number, model: string) {
  if (id <= 0) return;
  const list = readConversationModels().filter(([key]) => key !== String(id));
  list.push([String(id), model]);
  try {
    localStorage.setItem(
      conversationModelsKey,
      JSON.stringify(list.slice(-conversationModelsKept)),
    );
  } catch {
    // storage full or blocked: the conversation's own model is used
  }
}

export const stack = new ConnectionStack();
const offline = loadPreferenceModels(getOfflineModels());
const chatSlice = createSlice({
  name: "chat",
  initialState: {
    history: [],
    historyMore: false,
    messages: [],
    conversations: {
      [-1]: { ...defaultConversation },
    },
    web: getBooleanMemory("web", false),
    current: -1,
    model: getModel(offline, getMemory("model")),
    model_list: getModelList(
      offline,
      getArrayMemory("model_mark_list"),
      getMemory("model"),
    ),
    market: false,
    mask_item: null,
    custom_masks: [],
    support_models: offline,
    incognito: false,
  } as initialStateType,
  reducers: {
    createMessage: (state, action) => {
      const { id, role, content } = action.payload as {
        id: number;
        role: string;
        content?: string;
      };

      const conversation = state.conversations[id];
      if (!conversation) return;

      conversation.messages.push({
        role: role ?? AssistantRole,
        content: content ?? "",
        end: role === AssistantRole ? false : undefined,
      });
    },
    fillMaskItem: (state) => {
      const conversation = state.conversations[-1];

      if (state.mask_item && conversation.messages.length === 0) {
        conversation.messages = [...state.mask_item.context];
        state.mask_item = null;
      }
    },
    updateMessage: (state, action) => {
      const { id, message } = action.payload as {
        id: number;
        message: StreamMessage;
      };
      const conversation = state.conversations[id];
      if (!conversation) return;

      // no answer to add to yet: start an empty one
      const last = conversation.messages[conversation.messages.length - 1];
      if (!last || last.role !== AssistantRole)
        conversation.messages.push({
          role: AssistantRole,
          content: "",
          end: false,
        });

      const instance = conversation.messages[conversation.messages.length - 1];
      if (message.message.length > 0) instance.content += message.message;
      if (message.keyword) instance.keyword = message.keyword;
      if (message.frozen) instance.frozen = message.frozen;
      // The final message carries the charged amount (0 when nothing was
      // charged); earlier messages carry an in-progress preview.
      if (message.end) {
        instance.quota = message.quota ?? 0;
        instance.end = message.end;
        instance.retry = message.retry;
        instance.regenerate = message.regenerate;
      } else if (message.quota) instance.quota = message.quota;
      instance.plan = message.plan;
    },
    removeMessage: (state, action) => {
      const { id, idx } = action.payload as { id: number; idx: number };
      const conversation = state.conversations[id];
      if (!conversation) return;

      conversation.messages.splice(idx, 1);
    },
    restartMessage: (state, action) => {
      const id = action.payload as number;
      const conversation = state.conversations[id];
      if (!conversation || conversation.messages.length === 0) return;

      // the new answer replaces the old one (the server drops it too)
      while (
        conversation.messages.length > 0 &&
        conversation.messages[conversation.messages.length - 1].role ===
          AssistantRole
      )
        conversation.messages.pop();

      conversation.messages.push({
        role: AssistantRole,
        content: "",
        end: false,
      });
    },
    editMessage: (state, action) => {
      const { id, idx, message } = action.payload as {
        id: number;
        idx: number;
        message: string;
      };
      const conversation = state.conversations[id];
      if (!conversation || conversation.messages.length <= idx) return;

      conversation.messages[idx].content = message;
    },
    stopMessage: (state, action) => {
      const { id } = action.payload as { id: number };
      const conversation = state.conversations[id];
      if (!conversation || conversation.messages.length === 0) return;

      conversation.messages[conversation.messages.length - 1].end = true;
    },
    setIncognito: (state, action) => {
      state.incognito = action.payload as boolean;
      // a fresh new chat in the chosen mode
      state.conversations[-1] = { ...defaultConversation };
      state.history = state.history.filter((item) => item.id !== -1);
      state.current = -1;
    },
    raiseConversation: (state, action) => {
      // raise conversation `-1` to target id
      const id = action.payload as number;
      const conversation = state.conversations[-1];
      if (!conversation || id === -1) return;

      state.conversations[id] = conversation;
      // the new chat is still shown: open it again after a reload (not when
      // the user already moved to another conversation)
      if (state.current === -1) {
        state.current = id;
        setNumberMemory("history_conversation", id);
      }

      state.conversations[-1] = { ...defaultConversation };
    },
    importConversation: (state, action) => {
      const { conversation, id } = action.payload as {
        conversation: ConversationSerialized;
        id: number;
      };

      if (state.conversations[id]) return;
      state.conversations[id] = conversation;
    },
    // replaceConversation puts the server's copy in place of the one shown
    // (it changed elsewhere: another device or tab, an answer cut off)
    replaceConversation: (state, action) => {
      const { conversation, id } = action.payload as {
        conversation: ConversationSerialized;
        id: number;
      };
      const local = state.conversations[id];
      if (!local) return;
      // an answer is pending here (just sent): the server's copy may not
      // have it yet
      const last = local.messages[local.messages.length - 1];
      if (last && last.end === false) return;
      state.conversations[id] = { ...local, ...conversation };
    },
    deleteConversation: (state, action) => {
      const id = action.payload as number;

      if (id === -1) return;

      state.history = state.history.filter((item) => item.id !== id);

      if (!state.conversations[id]) return;

      if (state.current === id) state.current = -1;
      delete state.conversations[id];
    },
    deleteAllConversation: (state) => {
      state.history = [];

      state.conversations = { [-1]: { ...defaultConversation } };
      state.current = -1;
    },
    setHistory: (state, action) => {
      state.history = action.payload as ConversationInstance[];
    },
    // the next page of older conversations (the sidebar's "load more")
    appendHistory: (state, action) => {
      const { data, more } = action.payload as {
        data: ConversationInstance[];
        more: boolean;
      };
      const seen = new Set(state.history.map((item) => item.id));
      state.history = [
        ...state.history,
        ...data.filter((item) => !seen.has(item.id)),
      ];
      state.historyMore = more;
    },
    setHistoryMore: (state, action) => {
      state.historyMore = action.payload as boolean;
    },
    preflightHistory: (state, action) => {
      const name = action.payload as string;

      // add a new history at the beginning
      state.history = [{ id: -1, name, message: [] }, ...state.history];
    },
    renameHistory: (state, action) => {
      const { id, name } = action.payload as { id: number; name: string };
      const conversation = state.history.find((item) => item.id === id);
      if (conversation) conversation.name = name;
    },
    setModel: (state, action) => {
      const model = action.payload as string;
      if (!model || model === "") return;
      if (!inChoice(state.support_models, model)) return;

      // if model is not in model list, add it
      // if (!state.model_list.includes(model)) {
      //   console.log("[model] auto add model to list:", model);
      //   state.model_list.push(model);
      //   setArrayMemory("model_mark_list", state.model_list);
      // }

      setMemory("model", model as string);
      if (!isGenerationModel(model)) setMemory(lastChatModelKey, model);
      state.model = model;
      // setCurrent brings the conversation's model back when it is opened
      // again: keep it up to date
      const conversation = state.conversations[state.current];
      if (conversation) conversation.model = model;
      rememberConversationModel(state.current, model);
    },
    setWeb: (state, action) => {
      setMemory("web", action.payload ? "true" : "false");
      state.web = action.payload as boolean;
    },
    toggleWeb: (state) => {
      const web = !state.web;
      setMemory("web", web ? "true" : "false");
      state.web = web;
    },
    setCurrent: (state, action) => {
      const current = action.payload as number;
      state.current = current;

      const conversation = state.conversations[current];
      if (!conversation) return;
      // the model last chosen in this conversation here, else the one of
      // its last message
      const remembered = rememberedConversationModel(current);
      const model =
        remembered && inChoice(state.support_models, remembered)
          ? remembered
          : conversation.model;
      if (model && inChoice(state.support_models, model)) {
        state.model = model;
        setMemory("model", model);
      }
    },
    addModelList: (state, action) => {
      const model = action.payload as string;
      if (
        inModel(state.support_models, model) &&
        !state.model_list.includes(model)
      ) {
        state.model_list.push(model);
        setArrayMemory("model_mark_list", state.model_list);
      }
    },
    removeModelList: (state, action) => {
      const model = action.payload as string;
      if (
        inModel(state.support_models, model) &&
        state.model_list.includes(model)
      ) {
        state.model_list = state.model_list.filter((item) => item !== model);
        setArrayMemory("model_mark_list", state.model_list);
      }
    },
    setMaskItem: (state, action) => {
      state.mask_item = action.payload as Mask;
    },
    clearMaskItem: (state) => {
      state.mask_item = null;
    },
    setCustomMasks: (state, action) => {
      state.custom_masks = action.payload as CustomMask[];
    },
    setSupportModels: (state, action) => {
      const models = action.payload as Model[];
      // the market could not be loaded (network failure): keep the current
      // (offline) list instead of wiping it and the selected model
      if (models.length === 0) return;

      state.support_models = models;
      state.model = getModel(models, getMemory("model"));
      // a conversation opened before the list arrived (a first visit, the
      // last one reopened after a reload) gets its model now (19.79)
      const open = state.conversations[state.current];
      if (state.current > 0 && open) {
        const remembered = rememberedConversationModel(state.current);
        const wanted =
          remembered && inChoice(models, remembered) ? remembered : open.model;
        if (wanted && inChoice(models, wanted)) {
          state.model = wanted;
          setMemory("model", wanted);
        }
      }
      state.model_list = getModelList(
        models,
        getArrayMemory("model_mark_list"),
        getMemory("model"),
      );

      setOfflineModels(models);
    },
  },
});

export const {
  setHistory,
  appendHistory,
  setHistoryMore,
  renameHistory,
  setCurrent,
  setModel,
  setWeb,
  toggleWeb,
  addModelList,
  removeModelList,
  setCustomMasks,
  setSupportModels,
  setMaskItem,
  clearMaskItem,
  fillMaskItem,
  createMessage,
  updateMessage,
  removeMessage,
  restartMessage,
  editMessage,
  stopMessage,
  raiseConversation,
  importConversation,
  replaceConversation,
  deleteConversation,
  deleteAllConversation,
  preflightHistory,
  setIncognito,
} = chatSlice.actions;
export const selectIncognito = (state: RootState): boolean =>
  state.chat.incognito;
export const selectHistoryMore = (state: RootState): boolean =>
  state.chat.historyMore;
export const selectHistory = (state: RootState): ConversationInstance[] =>
  state.chat.history;
export const selectConversations = (
  state: RootState,
): Record<number, ConversationSerialized> => state.chat.conversations;
export const selectModel = (state: RootState): string => state.chat.model;
export const selectWeb = (state: RootState): boolean => state.chat.web;
export const selectCurrent = (state: RootState): number => state.chat.current;
export const selectModelList = (state: RootState): string[] =>
  state.chat.model_list;
export const selectCustomMasks = (state: RootState): CustomMask[] =>
  state.chat.custom_masks;
export const selectSupportModels = (state: RootState): Model[] =>
  state.chat.support_models;
export const selectMaskItem = (state: RootState): Mask | null =>
  state.chat.mask_item;

// toggleSeq counts the clicks on conversations: a slow load must not show
// its conversation after another one was clicked.
let toggleSeq = 0;

// refreshConversation reads a conversation again in the background and
// shows the server's copy when it differs (written on another device or in
// another tab, or an answer that was cut off). Not while an answer is being
// written here.
function refreshConversation(
  dispatch: AppDispatch,
  id: number,
  shown?: Message[],
) {
  if (stack.getConnection(id)?.isStreaming()) return;
  loadConversation(id)
    .then((data) => {
      if (stack.getConnection(id)?.isStreaming()) return;
      const fresh = data.message ?? [];
      if (shown && sameMessages(shown, fresh)) return;
      dispatch(
        replaceConversation({
          id,
          conversation: { model: data.model, messages: fresh },
        }),
      );
    })
    .catch(() => undefined);
}

function sameMessages(a: Message[], b: Message[]): boolean {
  if (a.length !== b.length) return false;
  const last = a.length - 1;
  return last < 0 || a[last].content === b[last].content;
}

export function useConversationActions() {
  const dispatch = useDispatch();
  const conversations = useSelector(selectConversations);
  const current = useSelector(selectCurrent);
  const mask = useSelector(selectMaskItem);

  return {
    // incognito (19.105): start a new chat that is not saved, or go back
    setIncognito: (value: boolean) => {
      stack.remove(-1);
      dispatch(setIncognito(value));
    },
    toggle: async (id: number) => {
      const conversation = conversations[id];
      const seq = ++toggleSeq;
      setNumberMemory("history_conversation", id);
      if (!conversation) {
        const data = await loadConversationOnce(id);
        const props: ConversationSerialized = {
          model: data.model,
          messages: data.message,
        };
        dispatch(
          importConversation({
            conversation: props,
            id,
          }),
        );
        // another conversation was clicked while this one loaded: that
        // one is shown (this one stays loaded for later)
        if (seq !== toggleSeq) return;
      } else if (id > 0) {
        refreshConversation(dispatch, id, conversation.messages);
      }

      if (current === -1 && conversations[-1].messages.length === 0) {
        // current is mask, clear mask
        mask && dispatch(clearMaskItem());
      }

      dispatch(setCurrent(id));
    },
    // prefetch starts loading a conversation not opened yet (on hover)
    prefetch: (id: number) => {
      if (id > 0 && !conversations[id])
        loadConversationOnce(id).catch(() => undefined);
    },
    rename: async (id: number, name: string) => {
      const resp = await doRenameConversation(id, name);
      resp.status && dispatch(renameHistory({ id, name }));

      return resp;
    },
    remove: async (id: number) => {
      const state = await doDeleteConversation(id);
      if (state) {
        // its connection is closed too (it kept reconnecting, and an
        // answer still being written would have saved the conversation
        // again)
        stack.remove(id);
        dispatch(deleteConversation(id));
      }

      return state;
    },
    removeAll: async () => {
      const state = await doDeleteAllConversations();
      if (state) {
        stack.removeAll();
        dispatch(deleteAllConversation());
      }

      return state;
    },
    refresh: async () => {
      const page = await getConversationPage(0);
      dispatch(setHistory(page.data));
      dispatch(setHistoryMore(page.more));

      return page.data;
    },
    mask: (mask: Mask) => {
      dispatch(setMaskItem(mask));

      if (current !== -1) {
        dispatch(setCurrent(-1));
      }
    },
    selected: (model?: string) => {
      dispatch(setModel(model ?? ""));
    },
  };
}

export function useMessageActions() {
  const { t } = useTranslation();
  const dispatch = useDispatch();
  const { refresh } = useConversationActions();
  const current = useSelector(selectCurrent);
  const conversations = useSelector(selectConversations);
  const mask = useSelector(selectMaskItem);

  const model = useSelector(selectModel);
  const web = useSelector(selectWeb);
  const history = useSelector(historySelector);
  const context = useSelector(contextSelector);
  const temperature = useSelector(temperatureSelector);
  const top_p = useSelector(topPSelector);
  const top_k = useSelector(topKSelector);
  const presence_penalty = useSelector(presencePenaltySelector);
  const frequency_penalty = useSelector(frequencyPenaltySelector);
  const repetition_penalty = useSelector(repetitionPenaltySelector);
  const customSampling = useSelector(customSamplingSelector);
  // sent only when the user chose their own values (19.60)
  const sampling = customSampling
    ? {
        temperature,
        top_p,
        top_k,
        presence_penalty,
        frequency_penalty,
        repetition_penalty,
      }
    : {};
  const slim = useSelector(slimSelector);
  const effort = useSelector(effortSelector);
  const knowledge = useSelector(knowledgeSelector);
  const autoModels = useSelector(autoModelsSelector);
  const incognito = useSelector(selectIncognito);
  const saving = {
    auto_models: Object.keys(autoModels).length > 0 ? autoModels : undefined,
    slim,
    reasoning_effort: effort === "standard" ? undefined : effort,
    knowledge: knowledge || undefined,
  };

  return {
    send: async (
      message: string,
      using_model?: string,
      files?: { name: string; data: string }[],
      // effort: the thinking strength for this message only (the voice call
      // asks for "saving": shorter thinking, a quicker answer)
      options?: { voice?: boolean; effort?: string },
    ) => {
      if (
        current === -1 &&
        conversations[-1].messages.length === 0 &&
        !incognito
      ) {
        // preflight history if it's a new conversation (an incognito one
        // stays out of the sidebar)
        dispatch(preflightHistory(message));
      }

      // the new chat's connection must be in the chosen mode (19.105)
      if (current === -1 && stack.getConnection(-1)?.incognito !== incognito)
        stack.remove(-1);
      if (!stack.hasConnection(current)) {
        const conn = stack.createConnection(
          current,
          current === -1 && incognito,
        );

        if (current === -1 && mask && mask.context.length > 0) {
          conn.sendMaskEvent(t, mask);
          dispatch(fillMaskItem());
        }
      }

      const state = stack.send(current, t, {
        type: "chat",
        message,
        web,
        model: using_model || model,
        context: history,
        ignore_context: !context,
        ...sampling,
        ...saving,
        ...videoRequestFields(using_model || model),
        ...(files && files.length > 0 ? { files } : {}),
        ...(options?.voice ? { voice: true } : {}),
        ...(options?.effort ? { reasoning_effort: options.effort } : {}),
      });
      if (!state) return false;

      dispatch(
        createMessage({ id: current, role: UserRole, content: message }),
      );
      dispatch(createMessage({ id: current, role: AssistantRole }));

      return true;
    },
    stop: () => {
      const conn = stack.getConnection(current);
      if (!conn || !conn.isStreaming()) {
        // nothing is running here (the page was reloaded, the connection
        // dropped): just end the message
        dispatch(stopMessage({ id: current }));
        return;
      }
      stack.sendStopEvent(current, t);
      // the message ends when the server confirms (with the points
      // charged); a new message sent before that would take that reply.
      // If no reply comes, it is ended here after 5 seconds (not an answer
      // started after the stop; the connection's id may have changed from
      // -1 to the new conversation's meanwhile).
      const count = conn.getStreamCount();
      window.setTimeout(() => {
        if (conn.isStreaming() && conn.getStreamCount() === count)
          dispatch(stopMessage({ id: conn.id }));
      }, 5000);
    },
    // restart writes the last answer again; with another model (19.65:
    // "用 GPT 重新回答" after a Claude failure) only for this answer — the
    // selected model stays for the next messages
    restart: (using?: string) => {
      if (!stack.hasConnection(current)) {
        stack.createConnection(current);
      }
      const target = using || model;
      stack.sendRestartEvent(current, t, {
        web,
        model: target,
        context: history,
        ignore_context: !context,
        ...sampling,
        ...saving,
        ...videoRequestFields(target),
        message: "",
      });

      // remove the last message if it's from assistant and create a new message
      dispatch(restartMessage(current));
    },
    remove: (idx: number) => {
      if (idx < 0 || idx >= conversations[current].messages.length) return;

      dispatch(removeMessage({ id: current, idx }));

      if (!stack.hasConnection(current)) stack.createConnection(current);
      stack.sendRemoveEvent(current, t, idx);
    },
    edit: (idx: number, message: string) => {
      if (idx < 0 || idx >= conversations[current].messages.length) return;

      dispatch(editMessage({ id: current, idx, message }));
      if (!stack.hasConnection(current)) stack.createConnection(current);
      stack.sendEditEvent(current, t, idx, message);
    },
    receive: async (id: number, message: StreamMessage) => {
      dispatch(updateMessage({ id, message }));

      if (message.dropped && id > 0) {
        // the connection dropped while the answer was written: show what
        // the server kept
        window.setTimeout(() => refreshConversation(dispatch, id), 1500);
      }

      // raise conversation if it is -1
      if (id === -1 && message.conversation) {
        const target: number = message.conversation;
        dispatch(raiseConversation(target));
        stack.raiseConnection(target);
        await refresh();
      }
    },
  };
}

export function listenMessageEvent() {
  const actions = useMessageActions();

  return (e: ConnectionEvent) => {
    console.debug(`[conversation] receive event: ${e.event} (id: ${e.id})`);

    switch (e.event) {
      case "stop":
        actions.stop();
        break;
      case "restart":
        actions.restart();
        break;
      case "switch":
        actions.restart(e.message);
        break;
      case "remove":
        actions.remove(e.index ?? -1);
        break;
      case "edit":
        actions.edit(e.index ?? -1, e.message ?? "");
        break;
    }
  };
}

export function useMessages(): Message[] {
  const conversations = useSelector(selectConversations);
  const current = useSelector(selectCurrent);
  const mask = useSelector(selectMaskItem);

  return useMemo(() => {
    const messages = conversations[current]?.messages || [];
    const showMask = current === -1 && mask && messages.length === 0;
    return !showMask ? messages : mask?.context;
  }, [conversations, current, mask]);
}

export function useWorking(): boolean {
  const messages = useMessages();

  return useMemo(() => {
    if (messages.length === 0) return false;

    const last = messages[messages.length - 1];
    if (last.role !== AssistantRole || last.end === undefined) return false;
    return !last.end;
  }, [messages]);
}

export const updateMasks = async (dispatch: AppDispatch) => {
  const resp = await listMasks();
  resp.data && resp.data.length > 0 && dispatch(setCustomMasks(resp.data));

  return resp;
};

export const updateSupportModels = (dispatch: AppDispatch, models: Model[]) => {
  dispatch(setSupportModels(loadPreferenceModels(models)));
};

export default chatSlice.reducer;
