import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import {
  AlertTriangle,
  CalendarClock,
  Check,
  Info,
  Sparkles,
  Ticket,
} from "lucide-react";

import {
  getPaymentMethods,
  getPlans,
  PaymentMethods,
  Plan,
  PlansData,
  PLAN_REMIND_DAYS,
  planBonus,
  planExtra,
  PlanExamples,
  roughCount,
} from "@/payment/request.ts";
import RechargeDialog from "@/routes/wallet/RechargeDialog.tsx";
import { Button } from "@/components/ui/button.tsx";
import { cn } from "@/components/ui/lib/utils.ts";
import { useServerTime } from "@/utils/time.ts";

function points(value: number): string {
  return Number.isInteger(value) ? String(value) : value.toFixed(2);
}

// usageLine turns points into things a user can picture.
function usageLine(
  t: (key: string, options?: Record<string, unknown>) => string,
  plan: Plan,
  examples?: PlanExamples,
): string {
  const chat = examples?.chat_points
    ? roughCount(plan.points / examples.chat_points)
    : 0;
  const image = examples?.image_points
    ? roughCount(plan.points / examples.image_points)
    : 0;
  // "or Claude Sonnet" when it costs the same per turn (19.85)
  const alt =
    examples?.chat_points &&
    examples?.alt_points &&
    Math.abs(examples.alt_points - examples.chat_points) <=
      examples.chat_points * 0.02
      ? t("plan.examples-alt")
      : "";
  if (chat > 0 && image > 0) return t("plan.examples", { chat, image, alt });
  if (chat > 0) return t("plan.examples-chat", { chat, alt });
  if (image > 0) return t("plan.examples-image", { image });
  return "";
}

// topLine (19.85): the same card with only the dearest model, so a buyer
// who only uses Claude Fable knows it lasts about a quarter as long.
function topLine(
  t: (key: string, options?: Record<string, unknown>) => string,
  plan: Plan,
  examples?: PlanExamples,
): string {
  if (!examples?.top_points || !examples.chat_points) return "";
  if (examples.top_points < examples.chat_points * 1.5) return "";
  const top = roughCount(plan.points / examples.top_points);
  return top > 0 ? t("plan.examples-top", { top }) : "";
}

// MonthlyCardBox is the wallet's monthly card section: the running period
// (points left, end date) and the plans on sale. It is hidden when no plan
// is on sale and the user has no running period.
export default function MonthlyCardBox() {
  const { t } = useTranslation();
  const { format: time } = useServerTime();
  const [data, setData] = useState<PlansData | null>(null);
  const [methods, setMethods] = useState<PaymentMethods | null>(null);
  const [buying, setBuying] = useState<Plan | null>(null);

  const load = async () => setData(await getPlans());

  useEffect(() => {
    load();
    getPaymentMethods().then(setMethods);
  }, []);

  if (!data) return null;
  // the rule under the cards: dearer models and longer chats use points
  // faster (19.85)
  const ex = data.examples;
  // cards with different validity: "the more you buy, the longer it lasts"
  const tiered =
    new Set(
      (data.plans || []).filter((p) => p.enabled !== false).map((p) => p.days),
    ).size > 1;
  const ruleUsage =
    ex?.top_points && ex?.chat_points && ex.top_points >= ex.chat_points * 1.5
      ? t("plan.rule-usage", {
          times: Math.round((ex.top_points / ex.chat_points) * 10) / 10,
        })
      : t("plan.rule-usage-plain");
  const { current } = data;
  // cheapest on the left: 入门 → 标准 → 专业 (19.86), whatever the order
  // in the admin settings
  const plans = [...(data.plans || [])].sort(
    (a, b) => a.price - b.price || a.points - b.points,
  );
  if (plans.length === 0 && !current.active) return null;

  const canPay = !!methods && methods.methods.length > 0;
  const rate = methods?.points_per_yuan || 10;
  const remind =
    current.active &&
    current.remaining > 0 &&
    current.days_left <= PLAN_REMIND_DAYS;
  const used = Math.max(0, current.points - current.remaining);
  const percent =
    current.points > 0 ? Math.min(100, (used / current.points) * 100) : 0;

  return (
    <div
      className={`w-full h-fit mb-4 border rounded-lg p-5 bg-background flex flex-col gap-4`}
      id={`monthly-card`}
    >
      {canPay && methods && (
        <RechargeDialog
          open={buying !== null}
          onOpenChange={(open) => !open && setBuying(null)}
          methods={methods}
          plan={buying}
          renew={current.active}
          currentPlanId={current.plan_id}
          onPaid={load}
        />
      )}

      <div className={`flex flex-col gap-1`}>
        <div className={`text-xs text-secondary`}>{t("plan.title")}</div>
        {current.active ? (
          <div className={`flex flex-col gap-2`}>
            <div className={`text-2xl font-medium flex items-center`}>
              <CalendarClock className={`h-5 w-5 mr-1.5 text-primary`} />
              {current.plan_name}
            </div>
            <div className={`text-sm`}>
              {t("plan.remaining", {
                remaining: points(current.remaining),
                points: points(current.points),
              })}
            </div>
            <div className={`h-1.5 w-full rounded-full bg-muted`}>
              <div
                className={`h-1.5 rounded-full bg-primary`}
                style={{ width: `${percent}%` }}
              />
            </div>
            <div className={`text-xs text-secondary`}>
              {t("plan.expires", {
                time: time(current.expires_at),
                days: current.days_left,
              })}
            </div>
            {remind && (
              <div
                className={`flex flex-row items-start gap-1.5 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:text-amber-200`}
              >
                <AlertTriangle className={`h-3.5 w-3.5 mt-0.5 shrink-0`} />
                <span>
                  {t("plan.remind", {
                    days: current.days_left,
                    remaining: points(current.remaining),
                  })}
                </span>
              </div>
            )}
          </div>
        ) : (
          <div className={`text-sm text-secondary`}>{t("plan.none")}</div>
        )}
      </div>

      {plans.length > 0 && (
        <div className={`grid grid-cols-1 md:grid-cols-3 gap-6 md:gap-4 pt-2`}>
          {plans.map((plan) => {
            const same = current.active && current.plan_id === plan.id;
            const featured = !!plan.featured;
            const bonus = planBonus(plan, rate);
            const extra = planExtra(plan, rate);
            const usage = usageLine(t, plan, data.examples);
            const usageTop = topLine(t, plan, data.examples);
            // "rule of 100": under ¥100 a percentage looks bigger, above
            // it the amount does; both are true.
            const badge =
              bonus <= 0
                ? ""
                : plan.price < 100 || extra.money <= 0
                ? t("plan.bonus", { percent: bonus })
                : t("plan.bonus-money", { money: extra.money });
            return (
              <div
                key={plan.id}
                className={cn(
                  "relative rounded-lg border p-4 flex flex-col gap-2",
                  featured && "border-primary ring-1 ring-primary md:-my-1",
                  same && !featured && "border-primary",
                )}
              >
                {featured && (
                  <span
                    className={`absolute -top-3 left-1/2 -translate-x-1/2 flex flex-row items-center gap-1 rounded-full bg-primary px-3 py-0.5 text-xs font-medium text-primary-foreground whitespace-nowrap`}
                  >
                    <Sparkles className={`h-3 w-3`} />
                    {t("plan.featured")}
                  </span>
                )}
                <div className={`flex flex-row items-center gap-1.5`}>
                  <Ticket className={`h-4 w-4 text-primary`} />
                  <span className={`font-medium`}>{plan.name}</span>
                  {badge && (
                    <span
                      className={`ml-auto rounded-full bg-green-600/15 px-2 py-0.5 text-xs font-medium text-green-700 dark:text-green-400`}
                    >
                      {badge}
                    </span>
                  )}
                </div>
                <div className={`flex items-end gap-1`}>
                  <span className={`text-lg`}>¥</span>
                  <span className={`text-3xl font-bold`}>{plan.price}</span>
                </div>
                {/* point cards (19.86): how long the points last, not "a
                    month of use" */}
                <div className={`text-xs text-secondary -mt-1`}>
                  {t("plan.valid", { days: plan.days })}
                </div>
                <div className={`flex flex-col gap-1 text-sm`}>
                  <div className={`flex flex-row items-start gap-1.5`}>
                    <Check
                      className={`h-3.5 w-3.5 mt-1 shrink-0 text-green-600`}
                    />
                    <span>
                      {t("plan.points", { points: points(plan.points) })}
                    </span>
                  </div>
                  {usage && (
                    <div className={`flex flex-row items-start gap-1.5`}>
                      <Check
                        className={`h-3.5 w-3.5 mt-1 shrink-0 text-green-600`}
                      />
                      <span>{usage}</span>
                    </div>
                  )}
                  {usageTop && (
                    <div className={`flex flex-row items-start gap-1.5`}>
                      <Info
                        className={`h-3.5 w-3.5 mt-1 shrink-0 text-amber-600 dark:text-amber-400`}
                      />
                      <span className={`text-secondary`}>{usageTop}</span>
                    </div>
                  )}
                  {bonus > 0 && extra.money > 0 && (
                    <div className={`flex flex-row items-start gap-1.5`}>
                      <Check
                        className={`h-3.5 w-3.5 mt-1 shrink-0 text-green-600`}
                      />
                      <span>
                        {t("plan.bonus-line", {
                          percent: bonus,
                          money: extra.money,
                        })}
                      </span>
                    </div>
                  )}
                </div>
                {plan.description && (
                  <p
                    className={cn(
                      "text-sm whitespace-pre-wrap",
                      featured ? "text-foreground" : "text-secondary",
                    )}
                  >
                    {plan.description}
                  </p>
                )}
                <Button
                  className={`w-full`}
                  classNameWrapper={`mt-auto w-full pt-1`}
                  variant={featured ? "default" : "outline"}
                  disabled={!canPay}
                  onClick={() => setBuying(plan)}
                >
                  {same ? t("plan.renew") : t("plan.buy")}
                </Button>
              </div>
            );
          })}
        </div>
      )}

      <ul
        className={`text-xs text-secondary list-disc pl-4 flex flex-col gap-0.5`}
      >
        {ruleUsage && <li>{ruleUsage}</li>}
        {tiered && <li>{t("plan.rule-tier")}</li>}
        <li>{t("plan.rule-price")}</li>
        <li>{t("plan.rule-order")}</li>
        <li>{t("plan.rule-expire")}</li>
        <li>{t("plan.rule-renew")}</li>
        <li>{t("plan.rule-remind", { days: PLAN_REMIND_DAYS })}</li>
        <li>{t("plan.rule-flexible")}</li>
      </ul>
    </div>
  );
}
