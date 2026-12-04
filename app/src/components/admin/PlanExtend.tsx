import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { Button } from "@/components/ui/button.tsx";
import { Input } from "@/components/ui/input.tsx";
import { Label } from "@/components/ui/label.tsx";
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog.tsx";
import {
  extendPlans,
  getPlanExtensions,
  PlanExtension,
} from "@/payment/request.ts";
import ServerTime from "@/components/ServerTime.tsx";

// PlanExtend: outage compensation (19.59). When all models of one provider
// were unavailable for more than 6 hours in a row, every running monthly
// card is extended by 1 day (1 more for each further full 24 hours).
function PlanExtend() {
  const { t } = useTranslation();
  const [running, setRunning] = useState(0);
  const [history, setHistory] = useState<PlanExtension[]>([]);
  const [hours, setHours] = useState("");
  const [days, setDays] = useState(1);
  const [reason, setReason] = useState("");
  const [confirm, setConfirm] = useState(false);

  const load = async () => {
    const resp = await getPlanExtensions();
    if (resp.status) {
      setRunning(resp.running);
      setHistory(resp.data || []);
    }
  };

  useEffect(() => {
    load();
  }, []);

  // the rule on the pricing page: over 6 hours → 1 day, then +1 per full 24
  const suggested = (h: number) => (h > 6 ? 1 + Math.floor(h / 24) : 0);

  const submit = async () => {
    const resp = await extendPlans(days, reason);
    setConfirm(false);
    if (!resp.status) {
      toast.error(t("error"), { description: resp.error });
      return;
    }
    toast.success(t("admin-pay.extend-done", { count: resp.extended ?? 0 }));
    setReason("");
    await load();
  };

  return (
    <div className={`flex flex-col space-y-4`}>
      <p className={`text-sm text-muted-foreground`}>
        {t("admin-pay.extend-rule")}
      </p>
      <div className={`grid grid-cols-1 gap-4 md:grid-cols-3`}>
        <div className={`flex flex-col space-y-1.5`}>
          <Label>{t("admin-pay.extend-hours")}</Label>
          <Input
            type={`number`}
            min={0}
            value={hours}
            placeholder={`8`}
            onChange={(e) => {
              setHours(e.target.value);
              const h = parseFloat(e.target.value);
              if (!isNaN(h) && suggested(h) > 0) setDays(suggested(h));
            }}
          />
          <p className={`text-xs text-muted-foreground`}>
            {hours !== "" &&
              (suggested(parseFloat(hours) || 0) > 0
                ? t("admin-pay.extend-suggest", {
                    days: suggested(parseFloat(hours) || 0),
                  })
                : t("admin-pay.extend-short"))}
          </p>
        </div>
        <div className={`flex flex-col space-y-1.5`}>
          <Label>{t("admin-pay.extend-days")}</Label>
          <Input
            type={`number`}
            min={1}
            max={30}
            value={days}
            onChange={(e) => setDays(parseInt(e.target.value) || 0)}
          />
        </div>
        <div className={`flex flex-col space-y-1.5`}>
          <Label>{t("admin-pay.extend-reason")}</Label>
          <Input
            value={reason}
            placeholder={t("admin-pay.extend-reason-placeholder")}
            onChange={(e) => setReason(e.target.value)}
          />
        </div>
      </div>
      <div className={`flex flex-row flex-wrap items-center gap-3`}>
        <span className={`text-sm text-muted-foreground`}>
          {t("admin-pay.extend-running", { count: running })}
        </span>
        <div className={`grow`} />
        <Button
          disabled={days < 1 || days > 30 || reason.trim() === ""}
          onClick={() => setConfirm(true)}
        >
          {t("admin-pay.extend-button")}
        </Button>
      </div>
      {history.length > 0 && (
        <div className={`flex flex-col gap-1 text-xs text-muted-foreground`}>
          <div className={`font-medium text-foreground`}>
            {t("admin-pay.extend-history")}
          </div>
          {history.map((e) => (
            <div key={e.id}>
              <ServerTime value={e.created_at} /> ·{" "}
              {t("admin-pay.extend-history-item", {
                days: e.days,
                count: e.plans,
              })}{" "}
              · {e.reason}
            </div>
          ))}
        </div>
      )}
      <AlertDialog open={confirm} onOpenChange={setConfirm}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("admin-pay.extend-button")}</AlertDialogTitle>
            <AlertDialogDescription>
              {t("admin-pay.extend-confirm", { count: running, days })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("cancel")}</AlertDialogCancel>
            <Button loading={true} onClick={submit}>
              {t("confirm")}
            </Button>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}

export default PlanExtend;
