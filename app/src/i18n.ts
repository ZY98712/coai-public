import i18n from "i18next";
import { initReactI18next } from "react-i18next";
import { getMemory, setMemory } from "@/utils/memory.ts";
import cn from "@/resources/i18n/cn.json";

// Only Chinese (the default) is in the page's main code; the other
// languages, about 0.5 MB together, are loaded when chosen (19.77).
const loaders: Record<string, () => Promise<{ default: unknown }>> = {
  en: () => import("@/resources/i18n/en.json"),
  ru: () => import("@/resources/i18n/ru.json"),
  ja: () => import("@/resources/i18n/ja.json"),
  tw: () => import("@/resources/i18n/tw.json"),
};

export const langsProps: Record<string, string> = {
  cn: "简体中文",
  tw: "正體中文",
  en: "English",
  ru: "Русский",
  ja: "日本語",
};

export const supportedLanguages = ["cn", "en", "ru", "ja", "tw"];
export const defaultLanguage = "cn";

async function loadLanguage(lang: string): Promise<void> {
  if (lang === "cn" || i18n.hasResourceBundle(lang, "translation")) return;
  const loader = loaders[lang];
  if (!loader) return;
  const { default: bundle } = await loader();
  i18n.addResourceBundle(lang, "translation", bundle, true, true);
}

// resolves when the chosen language can be shown (the page waits for it,
// at most 3 seconds, so it does not flash in Chinese first)
export const i18nReady: Promise<void> = i18n
  .use(initReactI18next)
  .init({
    resources: { cn: { translation: cn } },
    lng: "cn",
    fallbackLng: "cn",
    interpolation: {
      escapeValue: false, // react already safes from xss
    },
  })
  .then(async () => {
    const lang = getLanguage();
    if (lang !== "cn") {
      await loadLanguage(lang);
      await i18n.changeLanguage(lang);
    }
    console.debug(`[i18n] initialized (language: ${i18n.language})`);
  })
  .catch((e) => console.warn(`[i18n] cannot load the language: ${e}`));

export default i18n;

export function getLanguage(): string {
  const storage = getMemory("language");

  if (storage && supportedLanguages.includes(storage)) {
    return storage;
  }

  return "cn";
}

export function setLanguage(i18n: any, lang: string): void {
  if (supportedLanguages.includes(lang)) {
    loadLanguage(lang)
      .then(() => i18n.changeLanguage(lang))
      .then(() =>
        console.debug(`[i18n] language changed (language: ${i18n.language})`),
      )
      .catch((e) => console.warn(`[i18n] cannot load ${lang}: ${e}`));
    setMemory("language", lang);
    return;
  }
  console.warn(`[i18n] language ${lang} is not supported`);
}
