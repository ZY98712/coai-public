import axios from "axios";
import { getErrorMessage } from "@/utils/base.ts";

// Registration sources (19.103): accounts registered in a period, grouped by
// the promotion channel they came from.

export type SourceRow = {
  source: string;
  registered: number;
  active: number; // used any points (gift included)
  paid: number; // topped up at least once
  amount: number; // yuan, refunds left out
  used: number; // points used
  conversion: number; // paid / registered, percent
};

export type SourceReport = {
  from: string;
  to: string;
  rows: SourceRow[];
  total: SourceRow;
  since: string; // counting started that day
};

export async function getSourceReport(
  from: string,
  to: string,
): Promise<{ status: boolean; data?: SourceReport; error?: string }> {
  try {
    const res = await axios.get("/admin/report/sources", {
      params: { from, to },
    });
    return res.data;
  } catch (e) {
    return { status: false, error: getErrorMessage(e) };
  }
}
