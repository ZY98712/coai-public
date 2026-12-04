import { useTranslation } from "react-i18next";
import {
  ArrowRight,
  CircleDollarSign,
  Download,
  KeyRound,
  LibraryBig,
  LogIn,
  MessageCircle,
  ThumbsUp,
  UserPlus,
  Wallet,
  Gift,
  Globe,
  Layers,
  Coins,
  ReceiptText,
  PiggyBank,
} from "lucide-react";
import React, { useMemo } from "react";
import { ScrollArea } from "@/components/ui/scroll-area.tsx";
import { Button } from "@/components/ui/button.tsx";
import router from "@/router.tsx";
import { appLogo, appName } from "@/conf/env.ts";
import {
  downloadPage,
  inApp,
  openNavItem,
  pricingPage,
} from "@/components/app/navigation.tsx";
import { useSelector } from "react-redux";
import { infoRegisterQuotaSelector } from "@/store/info.ts";
import { selectSupportModels } from "@/store/chat.ts";
import type { Model } from "@/api/types.tsx";
import { modelKind, modelVendor } from "@/conf/vendor.ts";
import { formatTurnYuan, turnYuan } from "@/utils/money.ts";
import ModelAvatar from "@/components/ModelAvatar.tsx";

type StepProps = {
  index: number;
  icon: React.ReactNode;
  title: string;
  children: React.ReactNode;
  action?: React.ReactNode;
};

function Step({ index, icon, title, children, action }: StepProps) {
  return (
    <div className={`flex flex-col gap-2 rounded-xl border bg-background p-4`}>
      <div className={`flex flex-row items-center gap-2`}>
        <span
          className={`flex h-7 w-7 shrink-0 items-center justify-center rounded-full bg-primary text-sm font-semibold text-primary-foreground`}
        >
          {index}
        </span>
        <span className={`text-secondary`}>{icon}</span>
        <h3 className={`text-base font-semibold`}>{title}</h3>
      </div>
      <div className={`text-sm text-secondary leading-relaxed`}>{children}</div>
      {action && <div className={`mt-auto pt-1`}>{action}</div>}
    </div>
  );
}

// popularModels picks one chat model per company (the first of each in
// the market, which the site owner orders), so visitors see what a normal
// chat turn costs before they register. Models without a per-token price
// are left out.
function popularModels(market: Model[]): Model[] {
  const seen = new Set<string>();
  const picked: Model[] = [];
  for (const model of market) {
    if (modelKind(model) !== 0 || turnYuan(model.price) <= 0) continue;
    const vendor = modelVendor(model).key;
    if (seen.has(vendor)) continue;
    seen.add(vendor);
    picked.push(model);
    if (picked.length === 4) break;
  }
  return picked;
}

// cheapestModel is the chat model with the lowest price for a normal turn
// (19.90: GPT-6 Luna), shown on its own so visitors see how little an
// everyday chat costs.
function cheapestModel(market: Model[]): Model | undefined {
  let best: Model | undefined;
  for (const model of market) {
    if (modelKind(model) !== 0 || model.free) continue;
    const yuan = turnYuan(model.price);
    if (yuan <= 0) continue;
    if (!best || yuan < turnYuan(best.price)) best = model;
  }
  return best;
}

// roundsFor10 is how many typical turns 10 yuan buys (rounded like the
// model cards).
function roundsFor10(yuan: number): string {
  const rounds = 10 / yuan;
  if (rounds >= 1000) return String(Math.round(rounds / 100) * 100);
  if (rounds >= 100) return String(Math.round(rounds / 10) * 10);
  if (rounds >= 1) return String(Math.floor(rounds));
  return "<1";
}

const whyPoints = [
  { icon: <Globe className={`h-4 w-4`} />, key: "why1" },
  { icon: <Layers className={`h-4 w-4`} />, key: "why2" },
  { icon: <Coins className={`h-4 w-4`} />, key: "why3" },
  { icon: <ReceiptText className={`h-4 w-4`} />, key: "why4" },
];

// Welcome is the home page for visitors who are not signed in. Models
// cannot be used without an account and a balance, so instead of an empty
// chat box it walks through the three steps: register, top up, start.
function Welcome() {
  const { t } = useTranslation();
  const gift = useSelector(infoRegisterQuotaSelector);
  const register = () => router.navigate("/register");
  const login = () => router.navigate("/login");
  const market = useSelector(selectSupportModels);
  const popular = useMemo(() => popularModels(market), [market]);
  const cheapest = useMemo(() => cheapestModel(market), [market]);

  return (
    <ScrollArea
      className={`w-full h-full bg-background`}
      classNameViewport={`[&>div]:!block`}
    >
      <div
        className={`mx-auto flex w-full max-w-4xl flex-col gap-8 px-4 py-8 md:py-14`}
      >
        <section className={`flex flex-col items-center gap-4 text-center`}>
          <img src={appLogo} alt="" className={`h-14 w-14`} />
          <h1 className={`text-2xl font-bold md:text-3xl`}>
            {t("welcome.title", { name: appName })}
          </h1>
          <p className={`max-w-2xl text-sm text-secondary md:text-base`}>
            {t("welcome.subtitle")}
          </p>
          {gift > 0 && (
            <div
              className={`flex flex-row items-center gap-1.5 rounded-full border border-green-500/40 bg-green-500/10 px-3 py-1 text-sm font-medium text-green-800 dark:text-green-200`}
            >
              <Gift className={`h-4 w-4 shrink-0`} />
              {t("welcome.gift", { quota: gift })}
            </div>
          )}
          <div className={`flex w-full flex-col gap-2 sm:w-auto sm:flex-row`}>
            <Button size={`lg`} className={`gap-2 px-8`} onClick={register}>
              <UserPlus className={`h-4 w-4`} />
              {t("welcome.register")}
            </Button>
            <Button
              size={`lg`}
              variant={`outline`}
              className={`gap-2 px-8`}
              onClick={login}
            >
              <LogIn className={`h-4 w-4`} />
              {t("welcome.login")}
            </Button>
          </div>
        </section>

        <section className={`grid grid-cols-2 gap-3 md:grid-cols-4`}>
          {whyPoints.map((point) => (
            <div
              key={point.key}
              className={`flex flex-col gap-1 rounded-xl border bg-background p-3`}
            >
              <div
                className={`flex flex-row items-center gap-1.5 text-sm font-semibold`}
              >
                <span className={`shrink-0 text-primary`}>{point.icon}</span>
                {t(`welcome.${point.key}-title`)}
              </div>
              <p className={`text-xs leading-relaxed text-secondary`}>
                {t(`welcome.${point.key}-text`)}
              </p>
            </div>
          ))}
        </section>

        <section className={`flex flex-col gap-3`}>
          <h2 className={`text-lg font-semibold`}>
            {t("welcome.steps-title")}
          </h2>
          <div className={`grid grid-cols-1 gap-3 md:grid-cols-3`}>
            <Step
              index={1}
              icon={<UserPlus className={`h-4 w-4`} />}
              title={t("welcome.step1-title")}
              action={
                <Button className={`w-full gap-1`} onClick={register}>
                  {t("welcome.register")}
                  <ArrowRight className={`h-4 w-4`} />
                </Button>
              }
            >
              {t("welcome.step1-text")}
            </Step>
            <Step
              index={2}
              icon={<Wallet className={`h-4 w-4`} />}
              title={t("welcome.step2-title")}
            >
              {gift > 0
                ? t("welcome.step2-text-gift", { quota: gift })
                : t("welcome.step2-text")}
            </Step>
            <Step
              index={3}
              icon={<MessageCircle className={`h-4 w-4`} />}
              title={t("welcome.step3-title")}
            >
              <p>{t("welcome.step3-chat")}</p>
              <p className={`mt-1.5 flex flex-row gap-1`}>
                <KeyRound className={`mt-0.5 h-3.5 w-3.5 shrink-0`} />
                <span>{t("welcome.step3-api")}</span>
              </p>
            </Step>
          </div>
        </section>

        {cheapest && (
          <section
            className={`flex flex-col gap-2 rounded-xl border border-green-500/40 bg-green-500/5 p-4`}
          >
            <div className={`flex flex-row items-center gap-2`}>
              <PiggyBank
                className={`h-5 w-5 shrink-0 text-green-700 dark:text-green-300`}
              />
              <h2 className={`text-base font-semibold`}>
                {t("welcome.cheap-title", { name: cheapest.name })}
              </h2>
            </div>
            <p className={`text-sm leading-relaxed`}>
              {t("welcome.cheap-price", {
                price: (turnYuan(cheapest.price) * 1000).toFixed(1),
                rounds: roundsFor10(turnYuan(cheapest.price)),
              })}
            </p>
            <p className={`text-sm leading-relaxed text-secondary`}>
              {t("welcome.cheap-can")}
            </p>
            <div>
              <Button
                variant={`outline`}
                size={`sm`}
                className={`gap-1.5`}
                onClick={() =>
                  openNavItem({ path: `${pricingPage}#luna`, external: true })
                }
              >
                <CircleDollarSign className={`h-4 w-4`} />
                {t("welcome.cheap-link")}
              </Button>
            </div>
          </section>
        )}

        {popular.length > 0 && (
          <section className={`flex flex-col gap-3`}>
            <h2 className={`text-lg font-semibold`}>
              {t("welcome.models-title")}
            </h2>
            <div className={`grid grid-cols-1 gap-2 sm:grid-cols-2`}>
              {popular.map((model) => {
                const yuan = turnYuan(model.price);
                return (
                  <div
                    key={model.id}
                    className={`flex flex-row items-center gap-3 rounded-xl border bg-background p-3`}
                  >
                    <ModelAvatar
                      model={model}
                      size={32}
                      className={`shrink-0`}
                    />
                    <div className={`flex min-w-0 flex-col`}>
                      <span className={`truncate text-sm font-medium`}>
                        {model.name}
                      </span>
                      <span className={`text-xs text-secondary`}>
                        {t("welcome.model-round", {
                          price: formatTurnYuan(yuan),
                        })}
                        {" · "}
                        {t("welcome.model-rounds", {
                          rounds: roundsFor10(yuan),
                        })}
                      </span>
                    </div>
                  </div>
                );
              })}
            </div>
            <p className={`text-xs leading-relaxed text-secondary`}>
              {t("welcome.models-note")}
            </p>
          </section>
        )}

        <section
          className={`flex flex-col items-center gap-3 border-t pt-6 text-sm text-secondary`}
        >
          <p>{t("welcome.look-first")}</p>
          <div className={`flex flex-row flex-wrap justify-center gap-2`}>
            <Button
              variant={`outline`}
              size={`sm`}
              className={`gap-1.5`}
              onClick={() => openNavItem({ path: pricingPage, external: true })}
            >
              <CircleDollarSign className={`h-4 w-4`} />
              {t("welcome.prices")}
            </Button>
            <Button
              variant={`outline`}
              size={`sm`}
              className={`gap-1.5`}
              onClick={() => openNavItem({ path: "/why.html", external: true })}
            >
              <ThumbsUp className={`h-4 w-4`} />
              {t("welcome.why")}
            </Button>
            <Button
              variant={`outline`}
              size={`sm`}
              className={`gap-1.5`}
              onClick={() => router.navigate("/model")}
            >
              <LibraryBig className={`h-4 w-4`} />
              {t("welcome.models")}
            </Button>
            {!inApp && (
              <Button
                variant={`outline`}
                size={`sm`}
                className={`gap-1.5`}
                onClick={() =>
                  openNavItem({ path: downloadPage, external: true })
                }
              >
                <Download className={`h-4 w-4`} />
                {t("welcome.download")}
              </Button>
            )}
          </div>
        </section>
      </div>
    </ScrollArea>
  );
}

export default Welcome;
