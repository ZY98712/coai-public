import axios from "axios";
import { CommonResponse } from "@/api/common.ts";
import { getErrorMessage } from "@/utils/base.ts";

// Top-ups through official WeChat Pay (Native) and Alipay (当面付) merchant
// accounts. The backend is in /payment (Go).

export type PaymentMethods = {
  methods: string[];
  min_amount: number;
  max_amount: number;
  points_per_yuan: number;
};

export async function getPaymentMethods(): Promise<PaymentMethods | null> {
  try {
    const res = await axios.get("/payment/methods");
    return res.data.status ? (res.data.data as PaymentMethods) : null;
  } catch (e) {
    console.warn(e);
    return null;
  }
}

export type CreatedOrder = {
  order_id: string;
  type: string;
  amount: string;
  quota: number;
  qr_url: string;
  qr_image: boolean; // qr_url is an image of the QR code (虎皮椒)
  pay_url: string; // payment page for mobile browsers (虎皮椒)
  expired_at: string;
  expires_in: number;
  plan_id?: string;
};

export type CreateOrderResponse = CommonResponse & { data?: CreatedOrder };

// amount is in yuan, at most two decimals.
export async function createPaymentOrder(
  type: string,
  amount: string,
): Promise<CreateOrderResponse> {
  try {
    const res = await axios.post("/payment/create", { type, amount });
    return res.data as CreateOrderResponse;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}

// Plans (monthly cards): the points are added at once and the part not
// used when the period ends is taken back.
export type Plan = {
  id: string;
  name: string;
  price: number; // yuan
  points: number;
  days: number;
  description: string;
  enabled: boolean;
  featured?: boolean; // recommended on the wallet page
};

// Usage examples from the current prices: points of a normal chat turn
// with the main model and of one picture with the cheap image model.
export type PlanExamples = {
  chat_model?: string;
  chat_points?: number;
  alt_model?: string; // costs the same per turn: "or Claude Sonnet" (19.85)
  alt_points?: number;
  top_model?: string; // the dearest chat model, Claude Fable (19.85)
  top_points?: number;
  image_model?: string;
  image_points?: number;
};

// Days before the end of a period from which the user is reminded.
export const PLAN_REMIND_DAYS = 3;

export type PlanStatus = {
  active: boolean;
  plan_id: string;
  plan_name: string;
  points: number; // plan points in this period
  remaining: number; // not used yet, taken back when the period ends
  expires_at: string;
  days_left: number;
};

export type PlansData = {
  plans: Plan[];
  current: PlanStatus;
  examples?: PlanExamples;
};

// planExtra is how many more points a plan gives than a top-up of the
// same price (0 when none), and what they would cost as a top-up.
export function planExtra(
  plan: Plan,
  pointsPerYuan: number,
): { points: number; money: number } {
  const extra = Math.round(plan.points - plan.price * pointsPerYuan);
  if (extra <= 0 || pointsPerYuan <= 0) return { points: 0, money: 0 };
  return { points: extra, money: Math.round(extra / pointsPerYuan) };
}

// roughCount rounds a count down (to tens from 100 on), so "about N" never
// promises more than the points buy.
export function roughCount(n: number): number {
  if (!isFinite(n) || n <= 0) return 0;
  return n >= 100 ? Math.floor(n / 10) * 10 : Math.floor(n);
}

// planBonus is how many more points (in %) a plan gives than a top-up of
// the same price; 0 when it gives none.
export function planBonus(plan: Plan, pointsPerYuan: number): number {
  if (plan.price <= 0 || pointsPerYuan <= 0) return 0;
  const percent = Math.round(
    (plan.points / (plan.price * pointsPerYuan) - 1) * 100,
  );
  return percent > 0 ? percent : 0;
}

export async function getPlans(): Promise<PlansData | null> {
  try {
    const res = await axios.get("/payment/plans");
    return res.data.status ? (res.data.data as PlansData) : null;
  } catch (e) {
    console.warn(e);
    return null;
  }
}

export async function createPlanOrder(
  type: string,
  plan_id: string,
): Promise<CreateOrderResponse> {
  try {
    const res = await axios.post("/payment/plan/create", { type, plan_id });
    return res.data as CreateOrderResponse;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}

export type OrderStatusResponse = CommonResponse & {
  order_state: boolean;
  expired: boolean;
  remaining_time: number;
  quota: number;
};

export async function getPaymentOrderStatus(
  order: string,
): Promise<OrderStatusResponse> {
  try {
    const res = await axios.get(`/payment/check/${order}`);
    return res.data as OrderStatusResponse;
  } catch (e) {
    return {
      status: false,
      error: getErrorMessage(e),
      order_state: false,
      expired: false,
      remaining_time: 0,
      quota: 0,
    };
  }
}

// Admin

export type PaymentOrder = {
  order_id: string;
  user_id: number;
  username?: string;
  type: string;
  amount: number; // fen
  quota: number;
  state: "pending" | "paid" | "expired" | "refunded" | "failed";
  trade_no: string;
  created_at: string;
  expired_at: string;
  paid_at: string;
  refunded_at?: string;
  refund_note?: string;
  plan_id?: string;
};

export type PaymentListResponse = CommonResponse & {
  data: PaymentOrder[];
  total: number;
  page_size: number;
};

export async function getPaymentOrders(
  page: number,
  search: string,
): Promise<PaymentListResponse> {
  try {
    const res = await axios.get("/admin/payment/view", {
      params: { page, search },
    });
    return res.data as PaymentListResponse;
  } catch (e) {
    return {
      status: false,
      error: getErrorMessage(e),
      data: [],
      total: 0,
      page_size: 20,
    };
  }
}

export type RecheckOrderResponse = CommonResponse & {
  order_state?: boolean;
  is_changed?: boolean;
};

export async function recheckOrderStatus(
  order: string,
): Promise<RecheckOrderResponse> {
  try {
    const res = await axios.get("/admin/payment/recheck", {
      params: { order },
    });
    return res.data as RecheckOrderResponse;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}

// Refunds: the admin refunds the money on the payment platform, then
// records it here; the order's points and the inviter's rebate are taken
// back.
export type RefundPreview = {
  order_id: string;
  username: string;
  amount: number; // fen
  quota: number; // points taken back
  balance: number; // user's points now
  after: number; // user's points after the refund
  commission: number; // rebate taken back, fen
  inviter: string;
  plan_note?: string; // why a plan order takes back fewer points
};

export async function getRefundPreview(
  order: string,
): Promise<CommonResponse & { data?: RefundPreview }> {
  try {
    const res = await axios.get("/admin/payment/refund", { params: { order } });
    return res.data;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}

export async function refundPaymentOrder(
  order_id: string,
  note: string,
): Promise<CommonResponse & { data?: RefundPreview }> {
  try {
    const res = await axios.post("/admin/payment/refund", { order_id, note });
    return res.data;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}

// The settings form. Secrets (private keys, APIv3 key) are never sent back
// by the server; leaving them empty keeps the stored values.
export type PaymentConfigForm = {
  notify_base: string;
  min_amount: number;
  max_amount: number;
  wechat: {
    enabled: boolean;
    app_id: string;
    mch_id: string;
    serial_no: string;
    private_key: string;
    apiv3_key: string;
    public_key_id: string;
    public_key: string;
  };
  alipay: {
    enabled: boolean;
    app_id: string;
    private_key: string;
    alipay_public_key: string;
  };
  xunhupay: {
    endpoint: string;
    wechat_enabled: boolean;
    wechat_app_id: string;
    wechat_app_secret: string;
    alipay_enabled: boolean;
    alipay_app_id: string;
    alipay_app_secret: string;
  };
};

export type PaymentConfigView = {
  notify_base: string;
  min_amount: number;
  max_amount: number;
  wechat: {
    enabled: boolean;
    app_id: string;
    mch_id: string;
    serial_no: string;
    public_key_id: string;
    public_key: string;
    private_key_set: boolean;
    apiv3_key_set: boolean;
    ready: boolean;
  };
  alipay: {
    enabled: boolean;
    app_id: string;
    alipay_public_key: string;
    private_key_set: boolean;
    ready: boolean;
  };
  xunhupay: {
    endpoint: string;
    wechat_enabled: boolean;
    wechat_app_id: string;
    wechat_secret_set: boolean;
    wechat_ready: boolean;
    alipay_enabled: boolean;
    alipay_app_id: string;
    alipay_secret_set: boolean;
    alipay_ready: boolean;
  };
};

export type PaymentConfigResponse = CommonResponse & {
  data?: PaymentConfigView;
  notify?: Record<string, string>;
};

export async function getPaymentConfig(): Promise<PaymentConfigResponse> {
  try {
    const res = await axios.get("/admin/payment/config");
    return res.data as PaymentConfigResponse;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}

export async function updatePaymentConfig(
  form: PaymentConfigForm,
): Promise<CommonResponse> {
  try {
    const res = await axios.post("/admin/payment/config", form);
    return res.data as CommonResponse;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}

export type AdminPlansResponse = CommonResponse & {
  data?: Plan[];
  points_per_yuan?: number;
  cost_per_point?: number; // upstream cost of one point, yuan
  payment_fee?: number; // share of the price the payment platform keeps
  target_margin?: number; // 0.3
};

export async function getAdminPlans(): Promise<AdminPlansResponse> {
  try {
    const res = await axios.get("/admin/payment/plans");
    return res.data as AdminPlansResponse;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}

export async function updateAdminPlans(
  plans: Plan[],
): Promise<AdminPlansResponse> {
  try {
    const res = await axios.post("/admin/payment/plans", plans);
    return res.data as AdminPlansResponse;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}

// Outage compensation (19.59): extend every running monthly card.
export type PlanExtension = {
  id: number;
  days: number;
  reason: string;
  plans: number;
  created_at: string;
};

export async function getPlanExtensions(): Promise<{
  status: boolean;
  running: number;
  data: PlanExtension[];
  error?: string;
}> {
  try {
    const res = await axios.get("/admin/payment/plan-extend");
    return res.data;
  } catch (e) {
    return { status: false, running: 0, data: [], error: getErrorMessage(e) };
  }
}

export async function extendPlans(
  days: number,
  reason: string,
): Promise<CommonResponse & { extended?: number }> {
  try {
    const res = await axios.post("/admin/payment/plan-extend", {
      days,
      reason,
    });
    return res.data;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}
