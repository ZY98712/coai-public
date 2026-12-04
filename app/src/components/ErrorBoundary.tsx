import React from "react";
import { AlertCircle, Download } from "lucide-react";
import { withTranslation, WithTranslation } from "react-i18next";
import { version } from "@/conf/bootstrap.ts";
import { getMemoryPerformance } from "@/utils/app.ts";
import { Button } from "@/components/ui/button.tsx";
import { saveAsFile } from "@/utils/dom.ts";
import { freshReload } from "@/utils/reload.ts";

type ErrorBoundaryProps = { children: React.ReactNode } & WithTranslation;

// A page chunk that cannot be loaded almost always means the page was opened
// before a site update (its old chunk names are gone) or during the restart.
// Reload once instead of showing the crash page; a second failure within a
// short time is shown as usual, so a real outage cannot cause a reload loop.
const chunkLoadError =
  /Failed to fetch dynamically imported module|Importing a module script failed|error loading dynamically imported module|Unable to preload CSS/i;
const chunkReloadKey = "chunk-reload-at";

function canReloadFor(error: Error | null): boolean {
  if (!error || !chunkLoadError.test(error.message || "")) return false;
  try {
    const last = Number(sessionStorage.getItem(chunkReloadKey) || "0");
    return Date.now() - last >= 30 * 1000;
  } catch {
    return false; // storage unavailable: show the error page
  }
}

class ErrorBoundary extends React.Component<
  ErrorBoundaryProps,
  { errorCaught: Error | null; reloading: boolean }
> {
  constructor(props: ErrorBoundaryProps) {
    super(props);
    this.state = { errorCaught: null, reloading: false };
  }

  static getDerivedStateFromError(error: Error) {
    return { errorCaught: error, reloading: canReloadFor(error) };
  }

  componentDidCatch() {
    if (!this.state.reloading) return;
    try {
      sessionStorage.setItem(chunkReloadKey, String(Date.now()));
    } catch {
      // checked readable in canReloadFor
    }
    void freshReload();
  }

  render() {
    if (this.state.reloading) return null;

    const { t } = this.props;
    const ua = navigator.userAgent || "unknown";
    const memory = getMemoryPerformance();
    const time = new Date().toLocaleString();
    const stamp = new Date().getTime();
    const path = window.location.pathname;

    const message = `Raised-Path: ${path}\nApp-Version: ${version}\nMemory-Usage: ${
      !isNaN(memory) ? memory.toFixed(2) + " MB" : "unknown"
    }\nLocale-Time: ${time}\nError-Message: ${
      this.state.errorCaught?.message || "unknown"
    }\nUser-Agent: ${ua}\nStack-Trace: ${
      this.state.errorCaught?.stack || "unknown"
    }`;

    return this.state.errorCaught ? (
      <div className={`error-boundary`}>
        <AlertCircle className={`h-12 w-12 mt-4 mb-6`} />
        <p className={`select-none text-2xl mb-4`}>{t("fatal")}</p>
        <div className={`error-provider`}>
          <p>Raised-Path: {path}</p>
          <p>App-Version: {version}</p>
          <p>
            Memory-Usage:{" "}
            {!isNaN(memory) ? memory.toFixed(2) + " MB" : "unknown"}
          </p>
          <p>Locale-Time: {time}</p>
          <p>Error-Message: {this.state.errorCaught.message}</p>
          <p>User-Agent: {ua}</p>
        </div>
        <div className={`error-action mt-4 mb-4`}>
          <Button onClick={() => saveAsFile(`error-${stamp}.log`, message)}>
            <Download className={`h-4 w-4 mr-2`} />
            {t("download-fatal-log")}
          </Button>
        </div>
        <div className={`error-tips select-none align-center`}>
          <p>{t("fatal-tips")}</p>
        </div>
      </div>
    ) : (
      this.props.children
    );
  }
}

export default withTranslation()(ErrorBoundary);
