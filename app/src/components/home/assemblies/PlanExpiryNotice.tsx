import { useState } from "react";
import { useSelector } from "react-redux";
import { useTranslation } from "react-i18next";
import { CalendarClock, X } from "lucide-react";
import { selectAuthenticated } from "@/store/auth.ts";
import { getPlans, PLAN_REMIND_DAYS, PlanStatus } from "@/payment/request.ts";
import { useEffectAsync } from "@/utils/hook.ts";
import { Button } from "@/components/ui/button.tsx";
import router from "@/router.tsx";

const dismissKey = "plan_expiry_dismissed";

function dismissedToday(expiresAt: string): boolean {
  try {
    return (
      localStorage.getItem(dismissKey) ===
      `${expiresAt}|${new Date().toDateString()}`
    );
  } catch {
    return false;
  }
}

// PlanExpiryNotice reminds a user whose monthly card ends within a few days
// that its unused points will be taken back. Closing it hides it for the
// rest of the day.
function PlanExpiryNotice() {
  const { t } = useTranslation();
  const auth = useSelector(selectAuthenticated);
  const [status, setStatus] = useState<PlanStatus | null>(null);
  const [hidden, setHidden] = useState(false);

  useEffectAsync(async () => {
    if (!auth) return setStatus(null);
    const data = await getPlans();
    setStatus(data?.current ?? null);
  }, [auth]);

  if (
    !auth ||
    hidden ||
    !status ||
    !status.active ||
    status.remaining <= 0 ||
    status.days_left > PLAN_REMIND_DAYS ||
    dismissedToday(status.expires_at)
  )
    return null;

  const close = () => {
    try {
      localStorage.setItem(
        dismissKey,
        `${status.expires_at}|${new Date().toDateString()}`,
      );
    } catch {
      // the notice still closes for this page view
    }
    setHidden(true);
  };

  return (
    <div
      className={`flex flex-row flex-wrap items-center gap-x-2 gap-y-1.5 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-1.5 text-xs text-amber-900 dark:text-amber-100`}
    >
      <CalendarClock className={`h-3.5 w-3.5 shrink-0`} />
      <span className={`flex-1 min-w-[12rem]`}>
        {t("plan.notice", {
          name: status.plan_name,
          days: status.days_left,
          remaining: Math.round(status.remaining * 100) / 100,
        })}
      </span>
      <div className={`flex flex-row gap-1.5`}>
        <Button
          size={`default-xs`}
          className={`h-6`}
          onClick={() => router.navigate("/wallet")}
        >
          {t("plan.notice-go")}
        </Button>
        <Button
          variant={`ghost`}
          size={`icon-xs`}
          className={`h-6 w-6`}
          onClick={close}
        >
          <X className={`h-3.5 w-3.5`} />
        </Button>
      </div>
    </div>
  );
}

export default PlanExpiryNotice;
