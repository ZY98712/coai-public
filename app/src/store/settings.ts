import { createSlice } from "@reduxjs/toolkit";
import {
  getBooleanMemory,
  getMemory,
  getNumberMemory,
  setBooleanMemory,
  setMemory,
  setNumberMemory,
} from "@/utils/memory.ts";
import { RootState } from "@/store/index.ts";
import { isMobile } from "@/utils/device.ts";

export const sendKeys = ["Ctrl + Enter", "Enter"];
export const initialSettings = {
  context: true,
  align: false,
  history: 8,
  sender: !isMobile(), // default [mobile: Ctrl + Enter, pc: Enter]
  max_tokens: 2000,
  temperature: 0.6,
  top_p: 1,
  top_k: 5,
  presence_penalty: 0,
  frequency_penalty: 0,
  repetition_penalty: 1,
  hide_model: false,
  hide_toolbar: false,
  hide_toolbar_text: false,
  slim: true,
  effort: "standard",
  long_tip: true,
  sensitive_check: true,
  custom_sampling: false,
  knowledge: false,
  voice_chat: false,
  pdf_native: false,
};

// Thinking strength sent with chat messages (OpenAI reasoning models):
// "saving" thinks less (cheaper), "deep" more, "standard" leaves the default.
export const effortLevels = ["auto", "saving", "standard", "deep"]; // "auto" (19.81): little thinking for simple messages

function readAutoModels(): Record<string, string> {
  try {
    const value = JSON.parse(getMemory("auto_models") || "{}");
    return value && typeof value === "object" ? value : {};
  } catch {
    return {};
  }
}

// customSampling: temperature, top_p, top_k and the penalties are sent only
// when the user turned this on (19.60); otherwise every model uses its own
// defaults. It used to send temperature 0.6 and top_k 5 with every message.
// Someone who changed these values before keeps them on.
function hadCustomSampling(): boolean {
  const changed = (key: string, old: number) => {
    const raw = getMemory(key);
    return raw !== "" && raw !== null && Number(raw) !== old;
  };
  return (
    changed("temperature", 0.6) ||
    changed("top_p", 1) ||
    changed("top_k", 5) ||
    changed("presence_penalty", 0) ||
    changed("frequency_penalty", 0) ||
    changed("repetition_penalty", 1)
  );
}

export const settingsSlice = createSlice({
  name: "settings",
  initialState: {
    dialog: false,
    context: getBooleanMemory("context", true), // keep context
    align: getBooleanMemory("align", false), // chat textarea align center
    history: getNumberMemory("history_context", 8), // max history context length
    sender: getBooleanMemory("sender", !isMobile()), // sender (false: Ctrl + Enter, true: Enter)
    max_tokens: getNumberMemory("max_tokens", 2000), // max tokens
    temperature: getNumberMemory("temperature", 0.6), // temperature
    top_p: getNumberMemory("top_p", 1), // top_p
    top_k: getNumberMemory("top_k", 5), // top_k
    presence_penalty: getNumberMemory("presence_penalty", 0), // presence_penalty
    frequency_penalty: getNumberMemory("frequency_penalty", 0), // frequency_penalty
    repetition_penalty: getNumberMemory("repetition_penalty", 1), // repetition_penalty
    custom_sampling: getBooleanMemory("custom_sampling", hadCustomSampling()),
    hide_model: getBooleanMemory("hide_model", false), // hide model
    hide_toolbar: getBooleanMemory("hide_toolbar", false), // hide toolbar
    hide_toolbar_text: getBooleanMemory("hide_toolbar_text", false), // hide toolbar text
    slim: getBooleanMemory("slim", true), // saving mode: cut old long answers
    effort: getMemory("effort", "standard") || "standard", // thinking strength
    long_tip: getBooleanMemory("long_tip", true), // tip when a chat gets long
    // tip when a much dearer model is picked (19.85)
    price_tip: getBooleanMemory("price_tip", true),
    // ask before sending ID card, phone or bank card numbers (19.58)
    sensitive_check: getBooleanMemory("sensitive_check", true),
    knowledge: getBooleanMemory("knowledge", false), // use my knowledge base
    // voice conversation: send what was said at once, read the answer aloud
    voice_chat: getBooleanMemory("voice_chat", false),
    pdf_native: getBooleanMemory("pdf_native", false), // send PDFs as original files
    auto_models: readAutoModels(), // "自动选模型": the model for each kind
    // the zone server times are shown in (19.84): the device's, or Beijing
    time_zone:
      getMemory("time_zone", "device") === "beijing" ? "beijing" : "device",
  },
  reducers: {
    toggleDialog: (state) => {
      state.dialog = !state.dialog;
    },
    setDialog: (state, action) => {
      state.dialog = action.payload as boolean;
    },
    openDialog: (state) => {
      state.dialog = true;
    },
    closeDialog: (state) => {
      state.dialog = false;
    },
    setContext: (state, action) => {
      state.context = action.payload as boolean;
      setBooleanMemory("context", action.payload);
    },
    setAlign: (state, action) => {
      state.align = action.payload as boolean;
      setBooleanMemory("align", action.payload);
    },
    setHistory: (state, action) => {
      state.history = action.payload as number;
      setNumberMemory("history_context", action.payload);
    },
    setSender: (state, action) => {
      state.sender = action.payload as boolean;
      setBooleanMemory("sender", action.payload);
    },
    setMaxTokens: (state, action) => {
      state.max_tokens = action.payload as number;
      setNumberMemory("max_tokens", action.payload);
    },
    setTemperature: (state, action) => {
      state.temperature = action.payload as number;
      setNumberMemory("temperature", action.payload);
    },
    setTopP: (state, action) => {
      state.top_p = action.payload as number;
      setNumberMemory("top_p", action.payload);
    },
    setTopK: (state, action) => {
      state.top_k = action.payload as number;
      setNumberMemory("top_k", action.payload);
    },
    setPresencePenalty: (state, action) => {
      state.presence_penalty = action.payload as number;
      setNumberMemory("presence_penalty", action.payload);
    },
    setFrequencyPenalty: (state, action) => {
      state.frequency_penalty = action.payload as number;
      setNumberMemory("frequency_penalty", action.payload);
    },
    setRepetitionPenalty: (state, action) => {
      state.repetition_penalty = action.payload as number;
      setNumberMemory("repetition_penalty", action.payload);
    },
    setHideModel: (state, action) => {
      state.hide_model = action.payload as boolean;
      setBooleanMemory("hide_model", action.payload);
    },
    setHideToolbar: (state, action) => {
      state.hide_toolbar = action.payload as boolean;
      setBooleanMemory("hide_toolbar", action.payload);
    },
    setHideToolbarText: (state, action) => {
      state.hide_toolbar_text = action.payload as boolean;
      setBooleanMemory("hide_toolbar_text", action.payload);
    },
    setSlim: (state, action) => {
      state.slim = action.payload as boolean;
      setBooleanMemory("slim", action.payload);
    },
    setEffort: (state, action) => {
      state.effort = action.payload as string;
      setMemory("effort", action.payload);
    },
    setTimeZone: (state, action) => {
      state.time_zone = action.payload === "beijing" ? "beijing" : "device";
      setMemory("time_zone", state.time_zone);
    },
    setCustomSampling: (state, action) => {
      state.custom_sampling = action.payload as boolean;
      setBooleanMemory("custom_sampling", action.payload);
    },
    setSensitiveCheck: (state, action) => {
      state.sensitive_check = action.payload as boolean;
      setBooleanMemory("sensitive_check", action.payload);
    },
    setLongTip: (state, action) => {
      state.long_tip = action.payload as boolean;
      setBooleanMemory("long_tip", action.payload);
    },
    setPriceTip: (state, action) => {
      state.price_tip = action.payload as boolean;
      setBooleanMemory("price_tip", action.payload);
    },
    setKnowledge: (state, action) => {
      state.knowledge = action.payload as boolean;
      setBooleanMemory("knowledge", action.payload);
    },
    setAutoModel: (state, action) => {
      const { kind, model } = action.payload as { kind: string; model: string };
      const next = { ...state.auto_models };
      if (model) next[kind] = model;
      else delete next[kind];
      state.auto_models = next;
      setMemory("auto_models", JSON.stringify(next));
    },
    setVoiceChat: (state, action) => {
      state.voice_chat = action.payload as boolean;
      setBooleanMemory("voice_chat", action.payload);
    },
    setPdfNative: (state, action) => {
      state.pdf_native = action.payload as boolean;
      setBooleanMemory("pdf_native", action.payload);
    },
    resetSettings: (state) => {
      state.context = initialSettings.context;
      state.align = initialSettings.align;
      state.history = initialSettings.history;
      state.sender = initialSettings.sender;
      state.max_tokens = initialSettings.max_tokens;
      state.temperature = initialSettings.temperature;
      state.top_p = initialSettings.top_p;
      state.top_k = initialSettings.top_k;
      state.presence_penalty = initialSettings.presence_penalty;
      state.frequency_penalty = initialSettings.frequency_penalty;
      state.repetition_penalty = initialSettings.repetition_penalty;
      state.hide_model = initialSettings.hide_model;
      state.hide_toolbar = initialSettings.hide_toolbar;
      state.hide_toolbar_text = initialSettings.hide_toolbar_text;
      state.sensitive_check = initialSettings.sensitive_check;
      state.custom_sampling = initialSettings.custom_sampling;

      setBooleanMemory("context", initialSettings.context);
      setBooleanMemory("align", initialSettings.align);
      setNumberMemory("history_context", initialSettings.history);
      setBooleanMemory("sender", initialSettings.sender);
      setNumberMemory("max_tokens", initialSettings.max_tokens);
      setNumberMemory("temperature", initialSettings.temperature);
      setNumberMemory("top_p", initialSettings.top_p);
      setNumberMemory("top_k", initialSettings.top_k);
      setNumberMemory("presence_penalty", initialSettings.presence_penalty);
      setNumberMemory("frequency_penalty", initialSettings.frequency_penalty);
      setNumberMemory("repetition_penalty", initialSettings.repetition_penalty);
      setBooleanMemory("hide_model", initialSettings.hide_model);
      setBooleanMemory("hide_toolbar", initialSettings.hide_toolbar);
      setBooleanMemory("hide_toolbar_text", initialSettings.hide_toolbar_text);
      setBooleanMemory("sensitive_check", initialSettings.sensitive_check);
      setBooleanMemory("custom_sampling", initialSettings.custom_sampling);
    },
  },
});

export const {
  toggleDialog,
  setDialog,
  openDialog,
  closeDialog,
  setContext,
  setAlign,
  setHistory,
  setSender,
  setMaxTokens,
  setTemperature,
  setTopP,
  setTopK,
  setPresencePenalty,
  setFrequencyPenalty,
  setRepetitionPenalty,
  resetSettings,
  setSlim,
  setEffort,
  setTimeZone,
  setLongTip,
  setPriceTip,
  setSensitiveCheck,
  setCustomSampling,
  setKnowledge,
  setPdfNative,
  setVoiceChat,
  setAutoModel,
  setHideModel,
  setHideToolbar,
  setHideToolbarText,
} = settingsSlice.actions;
export default settingsSlice.reducer;

export const dialogSelector = (state: RootState): boolean =>
  state.settings.dialog;
export const contextSelector = (state: RootState): boolean =>
  state.settings.context;
export const alignSelector = (state: RootState): boolean =>
  state.settings.align;
export const historySelector = (state: RootState): number =>
  state.settings.history;
export const senderSelector = (state: RootState): boolean =>
  state.settings.sender;
export const maxTokensSelector = (state: RootState): number =>
  state.settings.max_tokens;
export const temperatureSelector = (state: RootState): number =>
  state.settings.temperature;
export const topPSelector = (state: RootState): number => state.settings.top_p;
export const topKSelector = (state: RootState): number => state.settings.top_k;
export const presencePenaltySelector = (state: RootState): number =>
  state.settings.presence_penalty;
export const frequencyPenaltySelector = (state: RootState): number =>
  state.settings.frequency_penalty;
export const repetitionPenaltySelector = (state: RootState): number =>
  state.settings.repetition_penalty;
export const hideModelSelector = (state: RootState): boolean =>
  state.settings.hide_model;
export const hideToolbarSelector = (state: RootState): boolean =>
  state.settings.hide_toolbar;
export const hideToolbarTextSelector = (state: RootState): boolean =>
  state.settings.hide_toolbar_text;
export const slimSelector = (state: RootState): boolean => state.settings.slim;
export const effortSelector = (state: RootState): string =>
  state.settings.effort;
export const longTipSelector = (state: RootState): boolean =>
  state.settings.long_tip;
export const priceTipSelector = (state: RootState): boolean =>
  state.settings.price_tip;
export const customSamplingSelector = (state: RootState): boolean =>
  state.settings.custom_sampling;
export const sensitiveCheckSelector = (state: RootState): boolean =>
  state.settings.sensitive_check;
export const knowledgeSelector = (state: RootState): boolean =>
  state.settings.knowledge;
export const pdfNativeSelector = (state: RootState): boolean =>
  state.settings.pdf_native;
export const voiceChatSelector = (state: RootState): boolean =>
  state.settings.voice_chat;
export const autoModelsSelector = (state: RootState): Record<string, string> =>
  state.settings.auto_models;
