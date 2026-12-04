import axios from "axios";
import { getErrorMessage } from "@/utils/base.ts";

// Margin report (19.61): revenue, upstream cost and margin per model and
// day (admin panel → 毛利报表). The numbers are estimates from the points
// charged; see admin/margin.go.

export type MarginParams = {
  days: number;
  // a calendar month ("2026-11") instead of the last days (19.95); "" for days
  month: string;
  yuan_per_point: number;
  points_per_usd: number;
  cost_per_usd: number;
  fee_percent: number;
  // usage of admin accounts (root): only its cost, left out, or like a user
  admin: "cost" | "exclude" | "include";
};

export type MarginRow = {
  day: string;
  model: string;
  requests: number;
  free_requests: number;
  input_tokens: number;
  output_tokens: number;
  points: number;
  revenue: number;
  cost: number;
  fee: number;
  margin: number;
  test_requests: number; // admin requests counted as cost only
  test_cost: number; // their upstream cost (included in cost)
  loss_requests: number; // calls the site paid for alone (19.63)
  loss: number; // their upstream cost (not in cost)
  gift?: number; // face value of points given away (total only, 19.68)
  gift_points?: number; // points paid with the sign-up gift: in points, not in revenue (19.81)
};

// points given away in the period, by kind (19.68)
export type GiftRow = {
  kind: string; // invitation | package | commission | plan | plan_return | agent
  count: number;
  points: number;
  value: number; // yuan
};

// LossRow: one kind of upstream cost nobody was charged for.
export type LossRow = {
  kind: string; // uncharged | helper | empty | partial | image | video | anonymous | overdraft
  requests: number;
  cost: number;
  models?: { model: string; reason?: string; requests: number; cost: number }[]; // costliest first (19.72)
  // free gifts (signup 19.81, gift 19.91): gifts given in the period and
  // their points, accounts that used some, points used
  given?: number;
  given_points?: number;
  accounts?: number;
  points?: number;
};

// a model charged a different number of points per official dollar than
// usual (its price was set by hand); its points are costed at that rate (19.90)
export type ModelRate = {
  model: string;
  points_per_usd: number;
};

// fixed costs (19.92): domain, server... spread over the report's days
export type FixedCost = {
  name: string;
  amount: number;
  currency: "CNY" | "USD";
  period: "month" | "year";
};

export type FixedCostRow = FixedCost & { monthly: number; cost: number };

export type MarginReport = {
  params: MarginParams;
  // the period (19.95): first and last day, the months of fixed costs it
  // takes, days of the calendar month, part older than the usage log keeps
  from?: string;
  to?: string;
  months?: number;
  month_days?: number;
  incomplete?: boolean;
  available_months?: string[]; // this month first

  fixed?: FixedCostRow[];
  fixed_cost?: number;
  fixed_monthly?: number; // a month of them (19.93)
  net?: number; // margin less the fixed costs
  rates?: ModelRate[];
  rows: MarginRow[];
  models: MarginRow[];
  total: MarginRow;
  losses: LossRow[];
  gifts?: GiftRow[];
  paid: number;
  refunded: number;
  // test accounts (19.107): shown apart, in no figure
  excluded?: { accounts: number; requests: number; cost: number };
};

export const defaultMarginParams: MarginParams = {
  days: 30,
  month: "",
  yuan_per_point: 0.1,
  points_per_usd: 127.2,
  cost_per_usd: 7,
  fee_percent: 2.6,
  admin: "cost",
};

export async function getMarginReport(
  params: MarginParams,
): Promise<{ status: boolean; error?: string; data?: MarginReport }> {
  try {
    const resp = await axios.get("/admin/report/margin", { params });
    return resp.data;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}

// Points the site owner gave by hand (after-sales and the like), recorded on
// the margin page so they come off the revenue (19.83). Only a record: the
// balance is changed in the user admin.
export type ManualGift = {
  id: number;
  user_id: number;
  username: string;
  points: number;
  note: string;
  date: string; // 2026-11-22
};

export async function listManualGifts(
  days: number,
  month = "",
): Promise<{ status: boolean; error?: string; data?: ManualGift[] }> {
  try {
    const resp = await axios.get("/admin/report/gift/manual", {
      params: month ? { days, month } : { days },
    });
    return resp.data;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}

export async function createManualGift(form: {
  user: string;
  points: number;
  date: string;
  note: string;
}): Promise<{ status: boolean; error?: string; data?: ManualGift }> {
  try {
    const resp = await axios.post("/admin/report/gift/manual", form);
    return resp.data;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}

export async function deleteManualGift(
  id: number,
): Promise<{ status: boolean; error?: string }> {
  try {
    const resp = await axios.post("/admin/report/gift/manual/delete", { id });
    return resp.data;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}

export async function listFixedCosts(): Promise<{
  status: boolean;
  error?: string;
  data?: FixedCost[];
}> {
  try {
    const resp = await axios.get("/admin/report/fixed-costs");
    return resp.data;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}

export async function saveFixedCosts(
  costs: FixedCost[],
): Promise<{ status: boolean; error?: string; data?: FixedCost[] }> {
  try {
    const resp = await axios.post("/admin/report/fixed-costs", { costs });
    return resp.data;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}
