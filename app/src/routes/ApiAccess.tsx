import "@/assets/pages/package.less";
import { useState } from "react";
import { useDispatch, useSelector } from "react-redux";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import {
  Copy,
  ExternalLink,
  KeyRound,
  Lock,
  Plug,
  Power,
  Wand2,
  RotateCw,
  ShieldAlert,
} from "lucide-react";
import { ScrollArea } from "@/components/ui/scroll-area.tsx";
import { Button } from "@/components/ui/button.tsx";
import { Input } from "@/components/ui/input.tsx";
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from "@/components/ui/alert-dialog.tsx";
import { cn } from "@/components/ui/lib/utils.ts";
import AccountCard from "@/components/home/AccountCard.tsx";
import TokenManager from "@/components/home/TokenManager.tsx";
import SetupWizard from "@/components/home/SetupWizard.tsx";
import { selectInit } from "@/store/auth.ts";
import {
  apiReadySelector,
  getApiKey,
  keySelector,
  regenerateApiKey,
} from "@/store/api.ts";
import router from "@/router.tsx";
import { copyClipboard } from "@/utils/dom.ts";
import { useEffectAsync } from "@/utils/hook.ts";
import { CommonResponse, withNotify } from "@/api/common.ts";
import { docsEndpoint } from "@/conf/env.ts";

// MainKeyCard shows the key that comes with the account (moved here from
// the account page).
function MainKeyCard() {
  const { t } = useTranslation();
  const dispatch = useDispatch();
  const init = useSelector(selectInit);
  const apiKey = useSelector(keySelector);
  const [loading, setLoading] = useState(false);
  const [openReset, setOpenReset] = useState(false);

  const refresh = async () => {
    if (!init) return;

    setLoading(true);
    await getApiKey(dispatch);
    setLoading(false);
  };

  useEffectAsync(refresh, [init]);

  async function copyKey() {
    await copyClipboard(apiKey);
    toast.success(t("api.copied"), {
      description: t("api.copied-description"),
    });
  }

  async function resetKey() {
    const resp = await regenerateApiKey(dispatch);
    withNotify(t, resp as CommonResponse, true);

    if (resp.status) {
      setOpenReset(false);
    }
  }

  return (
    <AccountCard
      title={"api-page.main-key"}
      description={t("api-page.main-key-description")}
      icon={<Plug />}
    >
      <div className={`api-dialog`}>
        <div className={`api-wrapper flex flex-row space-x-1`}>
          <Button
            variant={`outline`}
            size={`icon-sm`}
            className={`shrink-0`}
            onClick={refresh}
          >
            <RotateCw
              className={cn("h-3.5 w-3.5", loading && "animate-spin")}
            />
          </Button>
          <Input
            type={`password`}
            value={apiKey}
            readOnly={true}
            classNameWrapper={`grow`}
            className={`text-xs h-8`}
          />
          <Button
            variant={`default`}
            className={`shrink-0`}
            size={`icon-sm`}
            onClick={copyKey}
          >
            <Copy className={`h-3.5 w-3.5`} />
          </Button>
        </div>
        <div className={`flex flex-row mt-2 items-center justify-center`}>
          <AlertDialog open={openReset} onOpenChange={setOpenReset}>
            <AlertDialogTrigger asChild>
              <Button
                variant={`destructive`}
                size={`default-sm`}
                className={`text-xs mr-2`}
              >
                <Power className={`h-3.5 w-3.5 mr-2`} />
                {t("api.reset")}
              </Button>
            </AlertDialogTrigger>
            <AlertDialogContent>
              <AlertDialogHeader>
                <AlertDialogTitle>{t("api.reset")}</AlertDialogTitle>
                <AlertDialogDescription>
                  {t("api.reset-description")}
                </AlertDialogDescription>
              </AlertDialogHeader>
              <AlertDialogFooter>
                <Button
                  variant={`destructive`}
                  loading={true}
                  onClick={resetKey}
                  unClickable
                >
                  {t("confirm")}
                </Button>
                <AlertDialogCancel>{t("cancel")}</AlertDialogCancel>
              </AlertDialogFooter>
            </AlertDialogContent>
          </AlertDialog>

          <Button
            variant={`outline`}
            size={`default-sm`}
            className={`text-xs`}
            asChild
          >
            <a href={docsEndpoint} target={`_blank`}>
              <ExternalLink className={`h-3.5 w-3.5 mr-2`} />
              {t("api.learn-more")}
            </a>
          </Button>
        </div>
      </div>
    </AccountCard>
  );
}

// ApiAccess is the "API" page: sub keys with the API address and the setup
// guides for common apps, then the account's main key.
function ApiAccess() {
  const { t } = useTranslation();
  const dispatch = useDispatch();
  const init = useSelector(selectInit);
  const ready = useSelector(apiReadySelector);
  const apiBase = window.location.origin;

  useEffectAsync(async () => {
    if (init) await getApiKey(dispatch);
  }, [init]);

  return (
    <ScrollArea
      className={`relative w-full h-full flex flex-col bg-background`}
      classNameViewport={`[&>div]:!block`}
    >
      <div
        className={`px-4 py-6 md:py-12 lg:py-16 h-full flex flex-col w-full max-w-3xl mx-auto space-y-4`}
      >
        <div className={`px-1 select-none`}>
          <h1 className={`text-xl font-semibold`}>{t("api-page.title")}</h1>
          <p className={`text-sm text-secondary mt-1`}>
            {t("api-page.description")}
          </p>
        </div>
        {!ready && (
          <div
            className={`flex flex-col gap-2 rounded-lg border border-amber-500/50 bg-amber-500/10 p-4 text-sm sm:flex-row sm:items-center`}
          >
            <Lock className={`h-4 w-4 shrink-0 text-amber-600`} />
            <span className={`grow`}>{t("api-page.locked")}</span>
            <Button
              size={`sm`}
              className={`shrink-0 whitespace-nowrap`}
              classNameWrapper={`shrink-0`}
              onClick={() => router.navigate("/wallet")}
            >
              {t("api-page.locked-action")}
            </Button>
          </div>
        )}
        {/* 19.97: the anti-jailbreak rule, before the first request */}
        <div
          className={`flex flex-row gap-2 rounded-lg border border-red-500/40 bg-red-500/5 p-4 text-sm`}
        >
          <ShieldAlert className={`mt-0.5 h-4 w-4 shrink-0 text-red-600`} />
          <span>
            {t("api-page.jailbreak-notice")}{" "}
            <a href={`/terms.html`} className={`underline`}>
              {t("api-page.jailbreak-terms")}
            </a>
          </span>
        </div>
        <ol
          className={`flex flex-col gap-2 rounded-lg border border-sky-500/40 bg-sky-500/5 p-4 text-sm`}
        >
          {[1, 2, 3, 4].map((n) => (
            <li key={n} className={`flex flex-row gap-2.5`}>
              <span
                className={`flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-primary text-xs font-semibold text-primary-foreground`}
              >
                {n}
              </span>
              <span>{t(`api-page.step${n}`, { base: apiBase })}</span>
            </li>
          ))}
        </ol>
        <AccountCard
          title={"key.title"}
          description={t("key.createTip")}
          icon={<KeyRound />}
        >
          <TokenManager />
        </AccountCard>
        <AccountCard
          title={"wizard.title"}
          description={t("wizard.description")}
          icon={<Wand2 />}
        >
          <SetupWizard />
        </AccountCard>
        <MainKeyCard />
      </div>
    </ScrollArea>
  );
}

export default ApiAccess;
