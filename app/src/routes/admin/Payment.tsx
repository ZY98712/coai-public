import React, { useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import {
  ArrowDown,
  ArrowUp,
  ChevronLeft,
  ChevronRight,
  Plus,
  RotateCw,
  Search,
  Trash2,
} from "lucide-react";

import {
  getAdminPlans,
  Plan,
  updateAdminPlans,
  getPaymentConfig,
  getPaymentOrders,
  PaymentConfigForm,
  PaymentConfigView,
  getRefundPreview,
  PaymentOrder,
  recheckOrderStatus,
  refundPaymentOrder,
  RefundPreview,
  updatePaymentConfig,
} from "@/payment/request.ts";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog.tsx";
import { withNotify } from "@/api/common.ts";
import { useEffectAsync } from "@/utils/hook.ts";
import PaymentHealth from "@/components/admin/PaymentHealth.tsx";
import PlanExtend from "@/components/admin/PlanExtend.tsx";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card.tsx";
import { Button } from "@/components/ui/button.tsx";
import { Badge } from "@/components/ui/badge.tsx";
import { Input } from "@/components/ui/input.tsx";
import { Label } from "@/components/ui/label.tsx";
import { Switch } from "@/components/ui/switch.tsx";
import { Textarea } from "@/components/ui/textarea.tsx";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table.tsx";
import ServerTime from "@/components/ServerTime.tsx";
import { useServerTime } from "@/utils/time.ts";

function yuan(fen: number): string {
  return (fen / 100).toFixed(2);
}

function RefundDialog({
  order,
  onClose,
  onDone,
}: {
  order: PaymentOrder | null;
  onClose: () => void;
  onDone: () => void;
}) {
  const { t } = useTranslation();
  const [preview, setPreview] = useState<RefundPreview | null>(null);
  const [note, setNote] = useState("");

  useEffectAsync(async () => {
    setPreview(null);
    setNote("");
    if (!order) return;
    const res = await getRefundPreview(order.order_id);
    if (res.status && res.data) setPreview(res.data);
    else {
      toast.error(t("admin-pay.refund-failed"), { description: res.error });
      onClose();
    }
  }, [order?.order_id]);

  const confirm = async () => {
    if (!order) return;
    const res = await refundPaymentOrder(order.order_id, note.trim());
    if (!res.status) {
      toast.error(t("admin-pay.refund-failed"), { description: res.error });
      return;
    }
    toast.success(t("admin-pay.refund-done"));
    onDone();
  };

  const row = (label: string, value: React.ReactNode, warn?: boolean) => (
    <div className={`flex flex-row justify-between gap-4 text-sm`}>
      <span className={`text-muted-foreground`}>{label}</span>
      <span className={warn ? `text-destructive font-medium` : `font-medium`}>
        {value}
      </span>
    </div>
  );

  return (
    <Dialog open={order !== null} onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("admin-pay.refund-title")}</DialogTitle>
          <DialogDescription>{t("admin-pay.refund-tip")}</DialogDescription>
        </DialogHeader>
        {preview ? (
          <div className={`flex flex-col gap-2`}>
            {row(t("admin-pay.user"), preview.username)}
            {row(t("admin-pay.refund-amount"), `¥${yuan(preview.amount)}`)}
            {row(t("admin-pay.refund-points"), preview.quota)}
            {preview.plan_note && (
              <p className={`text-xs text-amber-600 dark:text-amber-400`}>
                {preview.plan_note}
              </p>
            )}
            {row(
              t("admin-pay.refund-balance"),
              `${preview.balance.toFixed(2)} → ${preview.after.toFixed(2)}`,
              preview.after < 0,
            )}
            {preview.commission > 0 &&
              row(
                t("admin-pay.refund-rebate"),
                `¥${yuan(preview.commission)}（${preview.inviter}）`,
              )}
            {preview.after < 0 && (
              <p className={`text-xs text-destructive`}>
                {t("admin-pay.refund-negative")}
              </p>
            )}
            <Input
              className={`mt-2`}
              value={note}
              maxLength={200}
              placeholder={t("admin-pay.refund-note")}
              onChange={(e) => setNote(e.target.value)}
            />
          </div>
        ) : (
          <p className={`text-sm text-muted-foreground`}>…</p>
        )}
        <DialogFooter>
          <Button variant={`outline`} onClick={onClose}>
            {t("cancel")}
          </Button>
          <Button
            variant={`destructive`}
            disabled={!preview}
            loading={true}
            onClick={confirm}
          >
            {t("admin-pay.refund-confirm")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function OrderTable() {
  const { t } = useTranslation();
  const { format: time } = useServerTime();
  const [orders, setOrders] = useState<PaymentOrder[]>([]);
  const [total, setTotal] = useState(0);
  const [pageSize, setPageSize] = useState(20);
  const [page, setPage] = useState(0);
  const [search, setSearch] = useState("");
  const [loading, setLoading] = useState(false);
  const [refunding, setRefunding] = useState<PaymentOrder | null>(null);

  const load = async (nextPage = page, query = search) => {
    setLoading(true);
    const res = await getPaymentOrders(nextPage, query);
    setLoading(false);
    if (!res.status) {
      withNotify(t, res);
      return;
    }
    setOrders(res.data ?? []);
    setTotal(res.total);
    setPageSize(res.page_size || 20);
  };

  useEffectAsync(async () => load(page), [page]);

  const recheck = async (order: PaymentOrder) => {
    const res = await recheckOrderStatus(order.order_id);
    if (!res.status) {
      withNotify(t, res);
      return;
    }
    toast.info(
      res.is_changed
        ? t("admin-pay.recheck-credited")
        : res.order_state
        ? t("admin-pay.recheck-paid")
        : t("admin-pay.recheck-unpaid"),
    );
    await load();
  };

  const pages = Math.max(1, Math.ceil(total / pageSize));

  const stateBadge = (state: string) => {
    if (state === "paid") return <Badge>{t("admin-pay.state-paid")}</Badge>;
    if (state === "refunded")
      return (
        <Badge variant={`destructive`}>{t("admin-pay.state-refunded")}</Badge>
      );
    if (state === "expired")
      return <Badge variant={`outline`}>{t("admin-pay.state-expired")}</Badge>;
    if (state === "failed")
      return (
        <Badge variant={`destructive`}>{t("admin-pay.state-failed")}</Badge>
      );
    return <Badge variant={`secondary`}>{t("admin-pay.state-pending")}</Badge>;
  };

  return (
    <div className={`flex flex-col space-y-3`}>
      <RefundDialog
        order={refunding}
        onClose={() => setRefunding(null)}
        onDone={() => {
          setRefunding(null);
          load();
        }}
      />
      <div className={`flex flex-row items-center space-x-2`}>
        <Input
          value={search}
          placeholder={t("admin-pay.search")}
          onChange={(e) => setSearch(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter") {
              setPage(0);
              load(0, search);
            }
          }}
        />
        <Button
          variant={`outline`}
          size={`icon`}
          className={`shrink-0`}
          onClick={() => {
            setPage(0);
            load(0, search);
          }}
        >
          <Search className={`h-4 w-4`} />
        </Button>
        <Button
          variant={`outline`}
          size={`icon`}
          className={`shrink-0`}
          onClick={() => load()}
        >
          <RotateCw className={`h-4 w-4 ${loading ? "animate-spin" : ""}`} />
        </Button>
      </div>
      <div className={`w-full overflow-x-auto`}>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className={`whitespace-nowrap`}>
                {t("admin-pay.time")}
              </TableHead>
              <TableHead className={`whitespace-nowrap`}>
                {t("admin-pay.user")}
              </TableHead>
              <TableHead className={`whitespace-nowrap`}>
                {t("admin-pay.method")}
              </TableHead>
              <TableHead className={`whitespace-nowrap`}>
                {t("admin-pay.amount")}
              </TableHead>
              <TableHead className={`whitespace-nowrap`}>
                {t("admin-pay.quota")}
              </TableHead>
              <TableHead className={`whitespace-nowrap`}>
                {t("admin-pay.state")}
              </TableHead>
              <TableHead className={`whitespace-nowrap`}>
                {t("admin-pay.order")}
              </TableHead>
              <TableHead></TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {orders.map((order) => (
              <TableRow key={order.order_id}>
                <TableCell className={`whitespace-nowrap`}>
                  <ServerTime value={order.created_at} />
                </TableCell>
                <TableCell className={`whitespace-nowrap`}>
                  {order.username || `#${order.user_id}`}
                </TableCell>
                <TableCell className={`whitespace-nowrap`}>
                  {t(`payment.${order.type}`)}
                </TableCell>
                <TableCell className={`whitespace-nowrap`}>
                  ¥{yuan(order.amount)}
                </TableCell>
                <TableCell className={`whitespace-nowrap`}>
                  {order.quota}
                  {order.plan_id && (
                    <Badge
                      variant={`outline`}
                      className={`ml-1.5`}
                      title={order.plan_id}
                    >
                      {t("admin-pay.plan-order")}
                    </Badge>
                  )}
                </TableCell>
                <TableCell
                  className={`whitespace-nowrap`}
                  title={
                    order.state === "refunded"
                      ? `${t("admin-pay.refunded-at")} ${time(
                          order.refunded_at,
                        )}${order.refund_note ? ` · ${order.refund_note}` : ""}`
                      : order.state === "failed"
                      ? order.refund_note
                      : undefined
                  }
                >
                  {stateBadge(order.state)}
                </TableCell>
                <TableCell
                  className={`whitespace-nowrap font-mono text-xs`}
                  title={order.trade_no}
                >
                  {order.order_id}
                </TableCell>
                <TableCell>
                  {(order.state === "pending" || order.state === "expired") && (
                    <Button
                      variant={`outline`}
                      size={`sm`}
                      loading={true}
                      onClick={() => recheck(order)}
                    >
                      {t("admin-pay.recheck")}
                    </Button>
                  )}
                  {order.state === "paid" && (
                    <Button
                      variant={`outline`}
                      size={`sm`}
                      onClick={() => setRefunding(order)}
                    >
                      {t("admin-pay.refund")}
                    </Button>
                  )}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
        {orders.length === 0 && (
          <p className={`text-sm text-muted-foreground text-center py-6`}>
            {t("admin-pay.empty")}
          </p>
        )}
      </div>
      {total > pageSize && (
        <div className={`flex flex-row items-center justify-end space-x-2`}>
          <span className={`text-xs text-muted-foreground`}>
            {page + 1} / {pages}
          </span>
          <Button
            variant={`outline`}
            size={`icon-sm`}
            disabled={page <= 0}
            onClick={() => setPage(page - 1)}
          >
            <ChevronLeft className={`h-4 w-4`} />
          </Button>
          <Button
            variant={`outline`}
            size={`icon-sm`}
            disabled={page + 1 >= pages}
            onClick={() => setPage(page + 1)}
          >
            <ChevronRight className={`h-4 w-4`} />
          </Button>
        </div>
      )}
    </div>
  );
}

const emptyForm: PaymentConfigForm = {
  notify_base: "",
  min_amount: 1,
  max_amount: 5000,
  wechat: {
    enabled: false,
    app_id: "",
    mch_id: "",
    serial_no: "",
    private_key: "",
    apiv3_key: "",
    public_key_id: "",
    public_key: "",
  },
  alipay: {
    enabled: false,
    app_id: "",
    private_key: "",
    alipay_public_key: "",
  },
  xunhupay: {
    endpoint: "",
    wechat_enabled: false,
    wechat_app_id: "",
    wechat_app_secret: "",
    alipay_enabled: false,
    alipay_app_id: "",
    alipay_app_secret: "",
  },
};

const XUNHU_ENDPOINTS = [
  "https://api.xunhupay.com",
  "https://api.dpweixin.com",
];

function Field({
  label,
  tip,
  children,
}: {
  label: string;
  tip?: string;
  children: React.ReactNode;
}) {
  return (
    <div className={`flex flex-col space-y-1.5`}>
      <Label>{label}</Label>
      {children}
      {tip && <p className={`text-xs text-muted-foreground`}>{tip}</p>}
    </div>
  );
}

function PaymentSettings() {
  const { t } = useTranslation();
  const [form, setForm] = useState<PaymentConfigForm>(emptyForm);
  const [view, setView] = useState<PaymentConfigView | null>(null);
  const [notify, setNotify] = useState<Record<string, string>>({});

  const load = async () => {
    const res = await getPaymentConfig();
    if (!res.status || !res.data || !res.data.wechat) {
      withNotify(t, res);
      return;
    }
    const v = res.data;
    setView(v);
    setNotify(res.notify ?? {});
    setForm({
      notify_base: v.notify_base || window.location.origin,
      min_amount: v.min_amount,
      max_amount: v.max_amount,
      wechat: {
        enabled: v.wechat.enabled,
        app_id: v.wechat.app_id,
        mch_id: v.wechat.mch_id,
        serial_no: v.wechat.serial_no,
        private_key: "",
        apiv3_key: "",
        public_key_id: v.wechat.public_key_id,
        public_key: v.wechat.public_key,
      },
      alipay: {
        enabled: v.alipay.enabled,
        app_id: v.alipay.app_id,
        private_key: "",
        alipay_public_key: v.alipay.alipay_public_key,
      },
      xunhupay: {
        endpoint: v.xunhupay.endpoint,
        wechat_enabled: v.xunhupay.wechat_enabled,
        wechat_app_id: v.xunhupay.wechat_app_id,
        wechat_app_secret: "",
        alipay_enabled: v.xunhupay.alipay_enabled,
        alipay_app_id: v.xunhupay.alipay_app_id,
        alipay_app_secret: "",
      },
    });
  };

  useEffectAsync(load, []);

  const save = async () => {
    const res = await updatePaymentConfig(form);
    withNotify(t, res, true);
    if (res.status) await load();
  };

  const secretTip = (set: boolean | undefined) =>
    set ? t("admin-pay.secret-set") : t("admin-pay.secret-unset");
  const w = form.wechat;
  const a = form.alipay;
  const setW = (patch: Partial<PaymentConfigForm["wechat"]>) =>
    setForm({ ...form, wechat: { ...w, ...patch } });
  const setA = (patch: Partial<PaymentConfigForm["alipay"]>) =>
    setForm({ ...form, alipay: { ...a, ...patch } });
  const x = form.xunhupay;
  const setX = (patch: Partial<PaymentConfigForm["xunhupay"]>) =>
    setForm({ ...form, xunhupay: { ...x, ...patch } });

  return (
    <div className={`flex flex-col space-y-6`}>
      <div className={`grid grid-cols-1 md:grid-cols-3 gap-4`}>
        <Field
          label={t("admin-pay.notify-base")}
          tip={t("admin-pay.notify-base-tip")}
        >
          <Input
            value={form.notify_base}
            placeholder={`https://chat.example.com`}
            onChange={(e) => setForm({ ...form, notify_base: e.target.value })}
          />
        </Field>
        <Field label={t("admin-pay.min-amount")}>
          <Input
            type={`number`}
            value={form.min_amount}
            onChange={(e) =>
              setForm({ ...form, min_amount: parseFloat(e.target.value) || 0 })
            }
          />
        </Field>
        <Field label={t("admin-pay.max-amount")}>
          <Input
            type={`number`}
            value={form.max_amount}
            onChange={(e) =>
              setForm({ ...form, max_amount: parseFloat(e.target.value) || 0 })
            }
          />
        </Field>
      </div>

      <div className={`flex flex-col space-y-4 border rounded-lg p-4`}>
        <div className={`flex flex-row items-center`}>
          <h3 className={`font-medium`}>{t("admin-pay.xunhu-title")}</h3>
          {(view?.xunhupay.wechat_ready || view?.xunhupay.alipay_ready) && (
            <Badge className={`ml-2`}>{t("admin-pay.ready")}</Badge>
          )}
        </div>
        <p className={`text-xs text-muted-foreground`}>
          {t("admin-pay.xunhu-tip")}
        </p>
        <Field
          label={t("admin-pay.xunhu-endpoint")}
          tip={t("admin-pay.xunhu-endpoint-tip")}
        >
          <div className={`flex flex-row flex-wrap gap-2`}>
            {XUNHU_ENDPOINTS.map((endpoint) => (
              <Button
                key={endpoint}
                variant={x.endpoint === endpoint ? `default` : `outline`}
                size={`sm`}
                onClick={() => setX({ endpoint })}
              >
                {endpoint.replace("https://", "")}
              </Button>
            ))}
          </div>
        </Field>
        <div className={`grid grid-cols-1 md:grid-cols-2 gap-4`}>
          <div className={`flex flex-col space-y-3 border rounded-md p-3`}>
            <div className={`flex flex-row items-center`}>
              <span className={`text-sm`}>{t("payment.xunhupay-wechat")}</span>
              <Switch
                className={`ml-auto`}
                checked={x.wechat_enabled}
                onCheckedChange={(wechat_enabled) => setX({ wechat_enabled })}
              />
            </div>
            <Field label={`APPID`}>
              <Input
                value={x.wechat_app_id}
                onChange={(e) => setX({ wechat_app_id: e.target.value })}
              />
            </Field>
            <Field
              label={`APPSECRET`}
              tip={secretTip(view?.xunhupay.wechat_secret_set)}
            >
              <Input
                type={`password`}
                autoComplete={`new-password`}
                value={x.wechat_app_secret}
                onChange={(e) => setX({ wechat_app_secret: e.target.value })}
              />
            </Field>
          </div>
          <div className={`flex flex-col space-y-3 border rounded-md p-3`}>
            <div className={`flex flex-row items-center`}>
              <span className={`text-sm`}>{t("payment.xunhupay-alipay")}</span>
              <Switch
                className={`ml-auto`}
                checked={x.alipay_enabled}
                onCheckedChange={(alipay_enabled) => setX({ alipay_enabled })}
              />
            </div>
            <Field label={`APPID`}>
              <Input
                value={x.alipay_app_id}
                onChange={(e) => setX({ alipay_app_id: e.target.value })}
              />
            </Field>
            <Field
              label={`APPSECRET`}
              tip={secretTip(view?.xunhupay.alipay_secret_set)}
            >
              <Input
                type={`password`}
                autoComplete={`new-password`}
                value={x.alipay_app_secret}
                onChange={(e) => setX({ alipay_app_secret: e.target.value })}
              />
            </Field>
          </div>
        </div>
        {notify.xunhupay && (
          <p className={`text-xs text-muted-foreground break-all`}>
            {t("admin-pay.notify-url")}: {notify.xunhupay}
          </p>
        )}
      </div>

      <div className={`flex flex-col space-y-4 border rounded-lg p-4`}>
        <div className={`flex flex-row items-center`}>
          <h3 className={`font-medium`}>{t("payment.wechatpay")}</h3>
          {view?.wechat.ready && (
            <Badge className={`ml-2`}>{t("admin-pay.ready")}</Badge>
          )}
          <Switch
            className={`ml-auto`}
            checked={w.enabled}
            onCheckedChange={(enabled) => setW({ enabled })}
          />
        </div>
        <p className={`text-xs text-muted-foreground`}>
          {t("admin-pay.wechat-tip")}
        </p>
        <div className={`grid grid-cols-1 md:grid-cols-2 gap-4`}>
          <Field label={`AppID`}>
            <Input
              value={w.app_id}
              onChange={(e) => setW({ app_id: e.target.value })}
            />
          </Field>
          <Field label={t("admin-pay.mch-id")}>
            <Input
              value={w.mch_id}
              onChange={(e) => setW({ mch_id: e.target.value })}
            />
          </Field>
          <Field label={t("admin-pay.serial-no")}>
            <Input
              value={w.serial_no}
              onChange={(e) => setW({ serial_no: e.target.value })}
            />
          </Field>
          <Field
            label={t("admin-pay.apiv3-key")}
            tip={secretTip(view?.wechat.apiv3_key_set)}
          >
            <Input
              type={`password`}
              autoComplete={`new-password`}
              value={w.apiv3_key}
              onChange={(e) => setW({ apiv3_key: e.target.value })}
            />
          </Field>
          <Field label={t("admin-pay.public-key-id")}>
            <Input
              value={w.public_key_id}
              placeholder={`PUB_KEY_ID_...`}
              onChange={(e) => setW({ public_key_id: e.target.value })}
            />
          </Field>
        </div>
        <Field
          label={t("admin-pay.merchant-private-key")}
          tip={secretTip(view?.wechat.private_key_set)}
        >
          <Textarea
            rows={3}
            value={w.private_key}
            placeholder={`-----BEGIN PRIVATE KEY-----`}
            onChange={(e) => setW({ private_key: e.target.value })}
          />
        </Field>
        <Field label={t("admin-pay.wechat-public-key")}>
          <Textarea
            rows={3}
            value={w.public_key}
            placeholder={`-----BEGIN PUBLIC KEY-----`}
            onChange={(e) => setW({ public_key: e.target.value })}
          />
        </Field>
        {notify.wechatpay && (
          <p className={`text-xs text-muted-foreground break-all`}>
            {t("admin-pay.notify-url")}: {notify.wechatpay}
          </p>
        )}
      </div>

      <div className={`flex flex-col space-y-4 border rounded-lg p-4`}>
        <div className={`flex flex-row items-center`}>
          <h3 className={`font-medium`}>{t("payment.alipay")}</h3>
          {view?.alipay.ready && (
            <Badge className={`ml-2`}>{t("admin-pay.ready")}</Badge>
          )}
          <Switch
            className={`ml-auto`}
            checked={a.enabled}
            onCheckedChange={(enabled) => setA({ enabled })}
          />
        </div>
        <p className={`text-xs text-muted-foreground`}>
          {t("admin-pay.alipay-tip")}
        </p>
        <Field label={`AppID`}>
          <Input
            value={a.app_id}
            onChange={(e) => setA({ app_id: e.target.value })}
          />
        </Field>
        <Field
          label={t("admin-pay.app-private-key")}
          tip={secretTip(view?.alipay.private_key_set)}
        >
          <Textarea
            rows={3}
            value={a.private_key}
            onChange={(e) => setA({ private_key: e.target.value })}
          />
        </Field>
        <Field label={t("admin-pay.alipay-public-key")}>
          <Textarea
            rows={3}
            value={a.alipay_public_key}
            onChange={(e) => setA({ alipay_public_key: e.target.value })}
          />
        </Field>
        {notify.alipay && (
          <p className={`text-xs text-muted-foreground break-all`}>
            {t("admin-pay.notify-url")}: {notify.alipay}
          </p>
        )}
      </div>

      <div className={`flex flex-row`}>
        <Button className={`ml-auto`} loading={true} onClick={save}>
          {t("admin.system.save")}
        </Button>
      </div>
    </div>
  );
}

// Cards give 20% more points than a top-up of the same price (version
// 19.18 raised model prices by 20%, so card users keep the old price).
const PLAN_BONUS = 1.2;

const newPlan = (rate: number): Plan => ({
  id: "",
  name: "",
  price: 30,
  points: Math.round(30 * rate * PLAN_BONUS),
  days: 30,
  description: "",
  enabled: true,
});

// PlanSettings edits the monthly cards on sale. Each plan shows how many
// more points it gives than a top-up and its gross margin when every point
// is used; below the 30% target it is flagged.
function PlanSettings() {
  const { t } = useTranslation();
  const [plans, setPlans] = useState<Plan[]>([]);
  const [rate, setRate] = useState(10);
  const [cost, setCost] = useState({
    point: 7 / 127.2,
    fee: 0.026,
    target: 0.3,
  });

  useEffectAsync(async () => {
    const res = await getAdminPlans();
    if (!res.status) {
      withNotify(t, res);
      return;
    }
    setPlans(res.data ?? []);
    if (res.points_per_yuan) setRate(res.points_per_yuan);
    if (res.cost_per_point)
      setCost({
        point: res.cost_per_point,
        fee: res.payment_fee ?? 0.026,
        target: res.target_margin ?? 0.3,
      });
  }, []);

  const edit = (index: number, patch: Partial<Plan>) =>
    setPlans(plans.map((p, i) => (i === index ? { ...p, ...patch } : p)));

  const number = (value: string) => {
    const n = parseFloat(value);
    return isNaN(n) ? 0 : n;
  };

  const save = async () => {
    const res = await updateAdminPlans(plans);
    if (!res.status) {
      withNotify(t, res);
      return;
    }
    setPlans(res.data ?? []);
    toast.success(t("admin-pay.plan-saved"));
  };

  return (
    <div className={`flex flex-col gap-4`}>
      {plans.length === 0 && (
        <p className={`text-sm text-muted-foreground`}>
          {t("admin-pay.plan-empty")}
        </p>
      )}
      {plans.map((plan, index) => {
        const base = Math.round(plan.price * rate * 100) / 100;
        const suggested = Math.round(plan.price * rate * PLAN_BONUS);
        const bonus = base > 0 ? Math.round((plan.points / base - 1) * 100) : 0;
        const margin =
          plan.price > 0
            ? 1 - cost.fee - (plan.points * cost.point) / plan.price
            : 0;
        const maxPoints = Math.floor(
          (plan.price * (1 - cost.fee - cost.target)) / cost.point,
        );
        return (
          <div
            key={index}
            className={`rounded-lg border p-4 grid grid-cols-1 md:grid-cols-2 gap-3`}
          >
            <Field label={t("admin-pay.plan-name")}>
              <Input
                value={plan.name}
                maxLength={20}
                placeholder={t("admin-pay.plan-name-placeholder")}
                onChange={(e) => edit(index, { name: e.target.value })}
              />
            </Field>
            <Field
              label={t("admin-pay.plan-id")}
              tip={t("admin-pay.plan-id-tip")}
            >
              <Input
                value={plan.id}
                maxLength={32}
                placeholder={`month`}
                onChange={(e) => edit(index, { id: e.target.value })}
              />
            </Field>
            <Field label={t("admin-pay.plan-price")}>
              <Input
                type={`number`}
                value={plan.price}
                onChange={(e) => edit(index, { price: number(e.target.value) })}
              />
            </Field>
            <Field
              label={t("admin-pay.plan-points")}
              tip={t("admin-pay.plan-points-tip", {
                base,
                bonus,
                margin: (margin * 100).toFixed(1),
                max: maxPoints,
              })}
            >
              <div className={`flex flex-row gap-2`}>
                <Input
                  type={`number`}
                  value={plan.points}
                  onChange={(e) =>
                    edit(index, { points: number(e.target.value) })
                  }
                />
                <Button
                  variant={`outline`}
                  className={`shrink-0 whitespace-nowrap`}
                  onClick={() => edit(index, { points: suggested })}
                >
                  {t("admin-pay.plan-points-fair")}
                </Button>
              </div>
              {plan.price > 0 && margin < cost.target && (
                <p className={`text-xs text-destructive`}>
                  {t("admin-pay.plan-points-warn", {
                    margin: (margin * 100).toFixed(1),
                    max: maxPoints,
                  })}
                </p>
              )}
            </Field>
            <Field label={t("admin-pay.plan-days")}>
              <Input
                type={`number`}
                value={plan.days}
                onChange={(e) =>
                  edit(index, { days: Math.round(number(e.target.value)) })
                }
              />
            </Field>
            <Field
              label={`${t("admin-pay.plan-enabled")} / ${t(
                "admin-pay.plan-featured",
              )}`}
              tip={t("admin-pay.plan-featured-tip")}
            >
              <div
                className={`flex flex-row flex-wrap items-center gap-3 min-h-10`}
              >
                <Switch
                  checked={plan.enabled}
                  onCheckedChange={(enabled) => edit(index, { enabled })}
                />
                <span className={`text-sm text-muted-foreground`}>
                  {t("admin-pay.plan-featured")}
                </span>
                <Switch
                  checked={!!plan.featured}
                  onCheckedChange={(featured) =>
                    // one recommended plan at a time
                    setPlans(
                      plans.map((p, i) => ({
                        ...p,
                        featured:
                          i === index
                            ? featured
                            : featured
                            ? false
                            : p.featured,
                      })),
                    )
                  }
                />
                <Button
                  variant={`outline`}
                  size={`icon-sm`}
                  className={`ml-auto`}
                  disabled={index === 0}
                  title={t("admin-pay.plan-up")}
                  onClick={() => {
                    const next = [...plans];
                    [next[index - 1], next[index]] = [
                      next[index],
                      next[index - 1],
                    ];
                    setPlans(next);
                  }}
                >
                  <ArrowUp className={`h-4 w-4`} />
                </Button>
                <Button
                  variant={`outline`}
                  size={`icon-sm`}
                  disabled={index === plans.length - 1}
                  title={t("admin-pay.plan-down")}
                  onClick={() => {
                    const next = [...plans];
                    [next[index + 1], next[index]] = [
                      next[index],
                      next[index + 1],
                    ];
                    setPlans(next);
                  }}
                >
                  <ArrowDown className={`h-4 w-4`} />
                </Button>
                <Button
                  variant={`ghost`}
                  size={`sm`}
                  className={`text-destructive`}
                  onClick={() => setPlans(plans.filter((_, i) => i !== index))}
                >
                  <Trash2 className={`h-4 w-4 mr-1`} />
                  {t("admin-pay.plan-remove")}
                </Button>
              </div>
            </Field>
            <div className={`md:col-span-2`}>
              <Field label={t("admin-pay.plan-description")}>
                <Textarea
                  value={plan.description}
                  maxLength={200}
                  rows={2}
                  placeholder={t("admin-pay.plan-description-placeholder")}
                  onChange={(e) => edit(index, { description: e.target.value })}
                />
              </Field>
            </div>
          </div>
        );
      })}
      <div className={`flex flex-row gap-2`}>
        <Button
          variant={`outline`}
          disabled={plans.length >= 10}
          onClick={() => setPlans([...plans, newPlan(rate)])}
        >
          <Plus className={`h-4 w-4 mr-1`} />
          {t("admin-pay.plan-add")}
        </Button>
        <Button className={`ml-auto`} loading={true} onClick={save}>
          {t("admin.system.save")}
        </Button>
      </div>
    </div>
  );
}

function Payment() {
  const { t } = useTranslation();
  return (
    <div className={`system`}>
      <Card className={`admin-card system-card`}>
        <CardHeader className={`select-none`}>
          <CardTitle>{t("admin-pay.orders")}</CardTitle>
        </CardHeader>
        <CardContent>
          <PaymentHealth />
          <OrderTable />
        </CardContent>
      </Card>
      <Card className={`admin-card system-card mt-4`}>
        <CardHeader className={`select-none`}>
          <CardTitle>{t("admin-pay.plans")}</CardTitle>
          <CardDescription>{t("admin-pay.plans-tip")}</CardDescription>
        </CardHeader>
        <CardContent>
          <PlanSettings />
        </CardContent>
      </Card>
      <Card className={`admin-card system-card mt-4`}>
        <CardHeader className={`select-none`}>
          <CardTitle>{t("admin-pay.extend-title")}</CardTitle>
          <CardDescription>{t("admin-pay.extend-tip")}</CardDescription>
        </CardHeader>
        <CardContent>
          <PlanExtend />
        </CardContent>
      </Card>
      <Card className={`admin-card system-card mt-4`}>
        <CardHeader className={`select-none`}>
          <CardTitle>{t("admin-pay.settings")}</CardTitle>
          <CardDescription>{t("admin-pay.settings-tip")}</CardDescription>
        </CardHeader>
        <CardContent>
          <PaymentSettings />
        </CardContent>
      </Card>
    </div>
  );
}

export default Payment;
