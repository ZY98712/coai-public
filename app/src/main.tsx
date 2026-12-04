import ReactDOM from "react-dom/client";
import App from "./App.tsx";
import "./conf/bootstrap.ts";
import { i18nReady } from "./i18n.ts";
import { loadMarkdown } from "@/components/Markdown.tsx";
import { loadModelIcons } from "@/components/ModelAvatar.tsx";
import "./assets/main.less";
import "./assets/globals.less";
import "./conf/bootstrap.ts";
import { captureInviteCode } from "@/api/affiliate.ts";
import { captureSource } from "@/api/source.ts";
import { dropFreshReloadMark, freshReload } from "@/utils/reload.ts";

captureInviteCode();
captureSource();
dropFreshReloadMark();

// After a site update, a page opened before it asks for files that are gone
// (the server now answers 404 for them): reload once to get the new version.
window.addEventListener("vite:preloadError", (event) => {
  try {
    const last = Number(sessionStorage.getItem("chunk-reload-at") || "0");
    if (Date.now() - last < 30 * 1000) return;
    sessionStorage.setItem("chunk-reload-at", String(Date.now()));
  } catch {
    return;
  }
  event.preventDefault();
  void freshReload();
});

function render() {
  ReactDOM.createRoot(document.getElementById("root")!).render(<App />);
  // fetch the parts loaded on their own (19.77) once the page is up
  const later =
    (window as any).requestIdleCallback ||
    ((f: () => void) => setTimeout(f, 300));
  later(() => {
    loadMarkdown().catch(() => {});
    loadModelIcons().catch(() => {});
  });
}

// a language other than Chinese is loaded first (at most 3 seconds)
Promise.race([
  i18nReady,
  new Promise((resolve) => setTimeout(resolve, 3000)),
]).finally(render);
