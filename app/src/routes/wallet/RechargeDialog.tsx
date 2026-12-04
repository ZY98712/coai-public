import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { useDispatch } from "react-redux";
import { QRCodeSVG } from "qrcode.react";
import { toast } from "sonner";
import {
  CheckCircle2,
  Clock,
  Copy,
  ExternalLink,
  RotateCw,
} from "lucide-react";

import {
  createPaymentOrder,
  createPlanOrder,
  CreatedOrder,
  getPaymentOrderStatus,
  PaymentMethods,
  Plan,
  planBonus,
} from "@/payment/request.ts";
import { PaymentButton } from "@/payment/icons.tsx";
import { refreshQuota } from "@/store/quota.ts";
import { AppDispatch } from "@/store";
import { isMobile } from "@/utils/device.ts";
import { copyClipboard } from "@/utils/dom.ts";
import { cn } from "@/components/ui/lib/utils.ts";
import { Button } from "@/components/ui/button.tsx";
import { Input } from "@/components/ui/input.tsx";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog.tsx";

const PRESETS = [10, 30, 50, 100, 200, 500];

type Stage = "select" | "pay" | "paid" | "expired";

type RechargeDialogProps = {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  methods: PaymentMethods;
  // Buy this plan (monthly card) instead of a top-up of any amount.
  plan?: Plan | null;
  renew?: boolean; // the user has a running period (points stack)
  currentPlanId?: string; // plan of that period
  onPaid?: () => void;
  // In top-up mode: a plan that gives more points for the same money, and
  // what to do when the user wants to see it.
  promo?: { plan: Plan; extra: number } | null;
  onPromo?: () => void;
};

function formatCountdown(seconds: number): string {
  const m = Math.floor(seconds / 60);
  const s = seconds % 60;
  return `${m}:${s < 10 ? "0" : ""}${s}`;
}

// normalizeAmount keeps at most two decimals ("10", "10.5", "10.50").
function normalizeAmount(value: string): string | null {
  const text = value.trim();
  if (!/^\d+(\.\d{1,2})?$/.test(text)) return null;
  return text;
}

function RechargeDialog({
  open,
  onOpenChange,
  methods,
  plan,
  renew,
  currentPlanId,
  onPaid,
  promo,
  onPromo,
}: RechargeDialogProps) {
  const { t } = useTranslation();
  const dispatch: AppDispatch = useDispatch();

  const [amount, setAmount] = useState("30");
  const [stage, setStage] = useState<Stage>("select");
  const [order, setOrder] = useState<CreatedOrder | null>(null);
  const [remaining, setRemaining] = useState(0);
  const [creating, setCreating] = useState("");
  const poller = useRef<ReturnType<typeof setTimeout> | null>(null);
  // the dialog's session: bumped when it closes, so an order created or a
  // check answered after that is ignored (19.71: closing while the order
  // was being created left a hidden poller, and the next card showed that
  // order)
  const session = useRef(0);

  const stopPolling = () => {
    if (poller.current) clearTimeout(poller.current);
    poller.current = null;
  };

  useEffect(() => {
    if (!open) {
      session.current++;
      stopPolling();
      setStage("select");
      setOrder(null);
    }
    return stopPolling;
  }, [open]);

  const valid = normalizeAmount(amount);
  const amountNumber = valid ? parseFloat(valid) : 0;
  const inRange =
    valid !== null &&
    amountNumber >= methods.min_amount &&
    amountNumber <= methods.max_amount;
  const canPay = plan ? true : inRange;

  // each check waits for the one before (19.71: a check every 2 s without
  // waiting, while one can take 10 s, showed "paid" several times)
  const startPolling = (created: CreatedOrder) => {
    stopPolling();
    const mine = ++session.current; // a check of an earlier order stops too
    const check = async () => {
      const status = await getPaymentOrderStatus(created.order_id);
      if (mine !== session.current) return;
      if (status.status) {
        setRemaining(status.remaining_time);
        if (status.order_state) {
          poller.current = null;
          setStage("paid");
          dispatch(refreshQuota());
          onPaid?.();
          toast.success(t("pay.success"), {
            description: t("pay.success-description", {
              quota: created.quota,
            }),
          });
          return;
        }
        if (status.expired) {
          poller.current = null;
          setStage("expired");
          return;
        }
      }
      poller.current = setTimeout(check, 2000);
    };
    poller.current = setTimeout(check, 2000);
  };

  const pay = async (type: string) => {
    if (!plan && (!valid || !inRange)) return;
    setCreating(type);
    const mine = session.current;
    const res = plan
      ? await createPlanOrder(type, plan.id)
      : await createPaymentOrder(type, valid as string);
    setCreating("");
    if (mine !== session.current) return; // closed meanwhile
    if (!res.status || !res.data) {
      toast.error(t("pay.create-failed"), { description: res.error });
      return;
    }
    setOrder(res.data);
    setRemaining(res.data.expires_in);
    setStage("pay");
    startPolling(res.data);
  };

  const isAlipay =
    order?.type === "alipay" || order?.type === "xunhupay-alipay";
  const mobile = isMobile();
  // WeChat refuses payment QR codes recognized from a saved picture. 虎皮椒's
  // doc: on phones, just go to `url` (it detects WeChat or a phone browser
  // itself) and do not show the QR code first; the QR code is for PCs. The
  // link can also be copied into WeChat if a phone browser cannot open it.
  const inWechat =
    typeof navigator !== "undefined" &&
    /MicroMessenger/i.test(navigator.userAgent);
  const wechatLink =
    order && mobile && order.type === "xunhupay-wechat" ? order.pay_url : "";
  const scanTip = isAlipay
    ? t("pay.scan-alipay")
    : wechatLink
    ? inWechat
      ? t("pay.wechat-in-app")
      : t("pay.wechat-mobile-tip")
    : mobile
    ? t("pay.scan-wechat-mobile")
    : t("pay.scan-wechat");
  const copyWechatLink = async () => {
    await copyClipboard(wechatLink);
    toast.success(t("pay.link-copied"));
  };
  // On phones, Alipay can be opened directly (official link or the 虎皮椒
  // payment page).
  const mobileLink =
    order && mobile && isAlipay
      ? order.type === "alipay"
        ? order.qr_url
        : order.pay_url
      : "";

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className={`max-w-md`}>
        <DialogHeader>
          <DialogTitle>
            {plan
              ? t(
                  renew && plan.id === currentPlanId
                    ? "plan.renew-title"
                    : "plan.buy-title",
                  {
                    name: plan.name,
                  },
                )
              : t("pay.title")}
          </DialogTitle>
          <DialogDescription>
            {plan
              ? t("plan.buy-description")
              : t("pay.description", { rate: methods.points_per_yuan })}
          </DialogDescription>
        </DialogHeader>

        {stage === "select" && plan && (
          <div className={`flex flex-col space-y-4`}>
            <div className={`rounded-lg border p-3 flex flex-col gap-1.5`}>
              <div className={`flex flex-row items-baseline justify-between`}>
                <span className={`font-medium`}>{plan.name}</span>
                <span className={`text-xl font-semibold`}>¥{plan.price}</span>
              </div>
              <p className={`text-sm`}>
                {t("plan.summary", { points: plan.points, days: plan.days })}
              </p>
              {planBonus(plan, methods.points_per_yuan) > 0 && (
                <p className={`text-sm text-green-700 dark:text-green-400`}>
                  {t("plan.bonus-detail", {
                    percent: planBonus(plan, methods.points_per_yuan),
                    base: Math.round(plan.price * methods.points_per_yuan),
                  })}
                </p>
              )}
              {plan.description && (
                <p className={`text-xs text-muted-foreground`}>
                  {plan.description}
                </p>
              )}
              <p className={`text-xs text-amber-600 dark:text-amber-400`}>
                {renew
                  ? t("plan.renew-rule", { days: plan.days })
                  : t("plan.expire-rule")}
              </p>
            </div>
            <div className={`flex flex-col space-y-2`}>
              {methods.methods.map((method) => (
                <PaymentButton
                  key={method}
                  method={method}
                  disabled={creating !== "" && creating !== method}
                  loading={true}
                  className={`w-full justify-center`}
                  onClick={() => pay(method)}
                />
              ))}
            </div>
          </div>
        )}

        {stage === "select" && !plan && (
          <div className={`flex flex-col space-y-4`}>
            <div className={`grid grid-cols-3 gap-2`}>
              {PRESETS.filter(
                (v) => v >= methods.min_amount && v <= methods.max_amount,
              ).map((value) => (
                <Button
                  key={value}
                  variant={`outline`}
                  className={cn(
                    "flex flex-col h-auto py-2",
                    amount === String(value) && "border-primary bg-muted",
                  )}
                  onClick={() => setAmount(String(value))}
                >
                  <span className={`text-base font-medium`}>¥{value}</span>
                  <span className={`text-xs text-muted-foreground`}>
                    {t("pay.points", {
                      points: value * methods.points_per_yuan,
                    })}
                  </span>
                </Button>
              ))}
            </div>

            <div className={`flex flex-col space-y-1.5`}>
              <div className={`flex flex-row items-center space-x-2`}>
                <span className={`shrink-0 text-sm`}>¥</span>
                <Input
                  value={amount}
                  inputMode={`decimal`}
                  placeholder={t("pay.custom-placeholder")}
                  onChange={(e) => setAmount(e.target.value)}
                />
              </div>
              <p
                className={cn(
                  "text-xs",
                  inRange ? "text-muted-foreground" : "text-destructive",
                )}
              >
                {inRange
                  ? t("pay.will-get", {
                      points:
                        Math.round(
                          amountNumber * methods.points_per_yuan * 100,
                        ) / 100,
                    })
                  : t("pay.range", {
                      min: methods.min_amount,
                      max: methods.max_amount,
                    })}
              </p>
            </div>

            {promo && (
              <button
                type={`button`}
                className={`rounded-md border border-green-500/40 bg-green-500/10 px-3 py-2 text-left text-xs text-green-800 dark:text-green-200`}
                onClick={onPromo}
              >
                {t("pay.plan-nudge", {
                  price: promo.plan.price,
                  name: promo.plan.name,
                  extra: promo.extra,
                })}{" "}
                <span className={`font-medium underline`}>
                  {t("pay.plan-nudge-go")}
                </span>
              </button>
            )}
            <div className={`flex flex-col space-y-2`}>
              {methods.methods.map((method) => (
                <PaymentButton
                  key={method}
                  method={method}
                  disabled={!canPay || (creating !== "" && creating !== method)}
                  loading={true}
                  className={`w-full justify-center`}
                  onClick={() => pay(method)}
                />
              ))}
            </div>
          </div>
        )}

        {stage === "pay" && order && (
          <div className={`flex flex-col items-center space-y-3 py-2`}>
            <p className={`text-2xl font-semibold`}>¥{order.amount}</p>
            {!wechatLink && (
              <div className={`rounded-lg bg-white p-3`}>
                {order.qr_image ? (
                  <img
                    src={order.qr_url}
                    alt={scanTip}
                    className={`w-[200px] h-[200px]`}
                  />
                ) : (
                  <QRCodeSVG value={order.qr_url} size={200} />
                )}
              </div>
            )}
            <p className={`text-sm text-center`}>{scanTip}</p>
            {wechatLink && (
              <Button asChild className={`w-full`} classNameWrapper={`w-full`}>
                <a href={wechatLink}>
                  <ExternalLink className={`h-4 w-4 mr-1`} />
                  {t("pay.pay-in-wechat")}
                </a>
              </Button>
            )}
            {wechatLink && !inWechat && (
              <Button
                variant={`outline`}
                className={`w-full`}
                classNameWrapper={`w-full`}
                onClick={copyWechatLink}
              >
                <Copy className={`h-4 w-4 mr-1`} />
                {t("pay.copy-link")}
              </Button>
            )}
            {mobileLink && (
              <Button
                asChild
                variant={`outline`}
                className={`w-full`}
                classNameWrapper={`w-full`}
              >
                <a href={mobileLink}>
                  <ExternalLink className={`h-4 w-4 mr-1`} />
                  {isAlipay ? t("pay.open-alipay") : t("pay.open-pay")}
                </a>
              </Button>
            )}
            <p
              className={`text-xs text-muted-foreground flex flex-row items-center`}
            >
              <Clock className={`h-3.5 w-3.5 mr-1`} />
              {t("pay.remaining", { time: formatCountdown(remaining) })}
            </p>
            <p className={`text-xs text-muted-foreground text-center`}>
              {t("pay.waiting")}
            </p>
          </div>
        )}

        {stage === "paid" && order && (
          <div className={`flex flex-col items-center space-y-3 py-6`}>
            <CheckCircle2 className={`h-12 w-12 text-green-500`} />
            <p className={`text-lg font-medium`}>{t("pay.success")}</p>
            <p className={`text-sm text-muted-foreground`}>
              {t("pay.success-description", { quota: order.quota })}
            </p>
            <Button
              className={`w-full`}
              classNameWrapper={`w-full`}
              onClick={() => onOpenChange(false)}
            >
              {t("close")}
            </Button>
          </div>
        )}

        {stage === "expired" && (
          <div className={`flex flex-col items-center space-y-3 py-6`}>
            <Clock className={`h-12 w-12 text-muted-foreground`} />
            <p className={`text-sm text-center`}>{t("pay.expired")}</p>
            <Button
              variant={`outline`}
              className={`w-full`}
              classNameWrapper={`w-full`}
              onClick={() => setStage("select")}
            >
              <RotateCw className={`h-4 w-4 mr-1`} />
              {t("pay.again")}
            </Button>
          </div>
        )}
      </DialogContent>
    </Dialog>
  );
}

export default RechargeDialog;
