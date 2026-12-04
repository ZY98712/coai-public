import "@/assets/common/404.less";
import { useRouteError } from "react-router-dom";
import { useEffect } from "react";
import { AlertCircle } from "lucide-react";
import { Button } from "@/components/ui/button.tsx";
import { useTranslation } from "react-i18next";
import { freshReload } from "@/utils/reload.ts";

// A page that failed to load or crashed. After a site update the old page
// files are gone, so a page opened before it cannot load its parts: reload
// once (not again within 30 seconds, so a real outage cannot loop). Other
// errors say so and offer a reload, instead of the "404 not found" page that
// was shown for every error.
const chunkLoadError =
  /Failed to fetch dynamically imported module|Importing a module script failed|error loading dynamically imported module|Unable to preload CSS|Loading chunk|ChunkLoadError/i;
const reloadKey = "chunk-reload-at";

function reloadOnce(): boolean {
  try {
    const last = Number(sessionStorage.getItem(reloadKey) || "0");
    if (Date.now() - last < 30 * 1000) return false;
    sessionStorage.setItem(reloadKey, String(Date.now()));
  } catch {
    return false;
  }
  void freshReload();
  return true;
}

function errorText(error: unknown): string {
  if (error instanceof Error) return error.message;
  if (typeof error === "object" && error && "statusText" in error)
    return String((error as { statusText: unknown }).statusText);
  return String(error ?? "");
}

function RouteError() {
  const { t } = useTranslation();
  const error = useRouteError();
  const message = errorText(error);
  const chunk = chunkLoadError.test(message);

  useEffect(() => {
    if (chunk) reloadOnce();
  }, [chunk]);

  return (
    <div className={`error-page`}>
      <AlertCircle className={`icon`} />
      <h1>{chunk ? t("update-reload-title") : t("fatal")}</h1>
      <p>{chunk ? t("update-reload-desc") : message}</p>
      <Button
        onClick={() => (chunk ? void freshReload() : window.location.reload())}
      >
        {t("reload")}
      </Button>
    </div>
  );
}

export default RouteError;
