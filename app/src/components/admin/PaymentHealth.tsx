import { useState } from "react";
import axios from "axios";
import { AlertTriangle, CheckCircle2 } from "lucide-react";
import { useEffectAsync } from "@/utils/hook.ts";
import router from "@/router.tsx";
import { useServerTime } from "@/utils/time.ts";

// A red warning on the admin pages while the payment provider refuses to
// create orders (backend: payment.recentFailures), so the admin learns of it
// before customers complain. The commonest cause is a 虎皮椒 account whose
// fee balance has run out ("您已欠费").

type Health = {
  count: number;
  last_at: string;
  reason: string;
  paid_at: string;
};

function advice(reason: string): string {
  if (/40029|欠费/.test(reason))
    return "虎皮椒提示商户账户已欠费：请登录虎皮椒后台充值「手续费余额」（不是续费），充上后立即恢复。";
  if (/sign|hash|appid|secret/i.test(reason))
    return "支付通道的 APPID / 密钥可能填错了，请在本页下方的「支付设置」里检查。";
  return "请登录支付通道后台查看账户状态，或检查本页下方的「支付设置」。";
}

export default function PaymentHealth({ link }: { link?: boolean }) {
  const { format: time } = useServerTime();
  const [health, setHealth] = useState<Health | null>(null);
  useEffectAsync(async () => {
    try {
      const res = await axios.get("/admin/payment/health");
      if (res.data?.status) setHealth(res.data.data as Health);
    } catch {
      /* not shown */
    }
  }, []);
  if (!health || health.count === 0) return null;

  const recovered = !!health.paid_at && health.paid_at > health.last_at;
  if (recovered)
    return (
      <div
        className={`mb-4 flex items-start gap-2 rounded-xl border border-green-600/30 bg-green-600/10 p-3 text-sm text-green-800 dark:text-green-300`}
      >
        <CheckCircle2 className={`mt-0.5 h-4 w-4 shrink-0`} />
        <span>
          最近 24 小时有 {health.count} 笔充值下单失败（最近一次{" "}
          {time(health.last_at)}），之后已经有用户付款成功，支付通道已恢复。
        </span>
      </div>
    );
  return (
    <div
      className={`mb-4 flex items-start gap-2 rounded-xl border border-destructive/40 bg-destructive/10 p-3 text-sm text-destructive`}
    >
      <AlertTriangle className={`mt-0.5 h-4 w-4 shrink-0`} />
      <div className={`flex flex-col gap-1`}>
        <span className={`font-semibold`}>
          用户现在可能充不了值：最近 24 小时有 {health.count}{" "}
          笔充值下单失败，最近一次 {time(health.last_at)}
        </span>
        <span>{advice(health.reason)}</span>
        <span className={`break-all text-xs opacity-80`}>
          支付通道返回：{health.reason}
        </span>
        {link && (
          <button
            className={`self-start text-xs underline`}
            onClick={() => router.navigate("/admin/pay")}
          >
            查看订单
          </button>
        )}
      </div>
    </div>
  );
}
