import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { Gift, Loader2, Plus, RotateCw, Server, Trash2 } from "lucide-react";
import { toast } from "sonner";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card.tsx";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table.tsx";
import { Button } from "@/components/ui/button.tsx";
import { Input } from "@/components/ui/input.tsx";
import { Label } from "@/components/ui/label.tsx";
import {
  defaultMarginParams,
  getMarginReport,
  MarginParams,
  MarginReport,
  MarginRow,
  GiftRow,
  LossRow,
  ManualGift,
  createManualGift,
  deleteManualGift,
  listManualGifts,
  FixedCost,
  FixedCostRow,
  listFixedCosts,
  saveFixedCosts,
} from "@/admin/api/margin.ts";
import { cn } from "@/components/ui/lib/utils.ts";
import { mobile } from "@/utils/device.ts";

// Margin report (19.61): what each model brought in, cost upstream and left
// over, per model and per day. The assumptions are editable (kept in this
// browser) because they depend on the exchange rate and the card mix.

const storeKey = "admin_margin_params";

function loadParams(): MarginParams {
  try {
    const raw = localStorage.getItem(storeKey);
    if (raw) return { ...defaultMarginParams, ...JSON.parse(raw) };
  } catch {
    // defaults
  }
  return defaultMarginParams;
}

// monthShare: how much of a month of fixed costs a calendar month takes
// (19.95): a past month 1, this month the share of it gone by.
function monthShare(
  t: (key: string, options?: Record<string, unknown>) => string,
  report: MarginReport,
): string {
  const total = report.month_days ?? 0;
  if (!total || report.params.days >= total)
    return t("admin-margin.month-share-full");
  return t("admin-margin.month-share-part", {
    days: report.params.days,
    total,
  });
}

function yuan(v: number): string {
  const text = Math.abs(v).toLocaleString(undefined, {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  });
  return v < 0 ? `-¥${text}` : `¥${text}`;
}

function percent(row: MarginRow): string {
  if (row.revenue <= 0) return "—";
  return `${((row.margin / row.revenue) * 100).toFixed(1)}%`;
}

// realPercent: the margin over the money really taken in, the revenue less
// the points given away and the discounts (19.72; their face value was in
// the revenue although no money came in, so margin / revenue was too low)
// netRevenue is the period's real income (19.90): points used at face
// value, less the points given away and the abnormal loss.
function netRevenue(row: MarginRow): number {
  return row.revenue - (row.gift ?? 0) - row.loss;
}

function realPercent(row: MarginRow): string {
  const real = netRevenue(row);
  if (real <= 0) return "—";
  return `${((row.margin / real) * 100).toFixed(1)}%`;
}

function tokens(v: number): string {
  if (v >= 1_000_000) return `${(v / 1_000_000).toFixed(2)}M`;
  if (v >= 1_000) return `${(v / 1_000).toFixed(1)}K`;
  return String(v);
}

function Tile({
  label,
  value,
  hint,
  tone,
}: {
  label: string;
  value: string;
  hint?: string;
  tone?: "good" | "bad";
}) {
  return (
    <div className={`flex min-w-0 flex-col rounded-md border px-3 py-2`}>
      <span className={`text-xs text-muted-foreground`}>{label}</span>
      <span
        className={cn(
          "text-lg font-semibold tabular-nums",
          tone === "good" && "text-emerald-600 dark:text-emerald-400",
          tone === "bad" && "text-red-600 dark:text-red-400",
        )}
      >
        {value}
      </span>
      {hint && <span className={`text-xs text-muted-foreground`}>{hint}</span>}
    </div>
  );
}

function MarginTable({ rows, byDay }: { rows: MarginRow[]; byDay: boolean }) {
  const { t } = useTranslation();
  if (rows.length === 0)
    return (
      <p className={`py-6 text-center text-sm text-muted-foreground`}>
        {t("admin-margin.empty")}
      </p>
    );
  return (
    <div className={`overflow-x-auto`}>
      <Table>
        <TableHeader>
          <TableRow className={`select-none whitespace-nowrap`}>
            {byDay && <TableHead>{t("admin-margin.day")}</TableHead>}
            <TableHead>{t("admin-margin.model")}</TableHead>
            <TableHead className={`text-right`}>
              {t("admin-margin.requests")}
            </TableHead>
            <TableHead className={`text-right`}>
              {t("admin-margin.tokens")}
            </TableHead>
            <TableHead className={`text-right`}>
              {t("admin-margin.points")}
            </TableHead>
            <TableHead className={`text-right`}>
              {t("admin-margin.revenue-col")}
            </TableHead>
            <TableHead className={`text-right`}>
              {t("admin-margin.cost")}
            </TableHead>
            <TableHead className={`text-right`}>
              {t("admin-margin.loss")}
            </TableHead>
            <TableHead className={`text-right`}>
              {t("admin-margin.margin")}
            </TableHead>
            <TableHead className={`text-right`}>
              {t("admin-margin.rate")}
            </TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((row) => (
            <TableRow
              key={`${row.day}|${row.model}`}
              className={`whitespace-nowrap tabular-nums`}
            >
              {byDay && <TableCell className={`text-xs`}>{row.day}</TableCell>}
              <TableCell className={`font-medium`}>{row.model}</TableCell>
              <TableCell className={`text-right`}>
                {row.requests}
                {row.free_requests > 0 && (
                  <span
                    className={`ml-1 text-xs text-muted-foreground`}
                    title={t("admin-margin.free-tip")}
                  >
                    ({t("admin-margin.free", { count: row.free_requests })})
                  </span>
                )}
                {row.test_requests > 0 && (
                  <span
                    className={`ml-1 text-xs text-muted-foreground`}
                    title={t("admin-margin.test-tip")}
                  >
                    ({t("admin-margin.test", { count: row.test_requests })})
                  </span>
                )}
              </TableCell>
              <TableCell className={`text-right text-xs`}>
                {tokens(row.input_tokens)} / {tokens(row.output_tokens)}
              </TableCell>
              <TableCell className={`text-right`}>
                {row.points}
                {(row.gift_points ?? 0) > 0 && (
                  <span
                    className={`ml-1 text-xs text-muted-foreground`}
                    title={t("admin-margin.gift-points-tip")}
                  >
                    (
                    {t("admin-margin.gift-points", {
                      points: row.gift_points,
                    })}
                    )
                  </span>
                )}
              </TableCell>
              <TableCell className={`text-right`}>
                {yuan(row.revenue)}
              </TableCell>
              <TableCell className={`text-right`}>{yuan(row.cost)}</TableCell>
              <TableCell
                className={cn(
                  "text-right",
                  row.loss > 0
                    ? "text-amber-700 dark:text-amber-400"
                    : "text-muted-foreground",
                )}
                title={
                  row.loss_requests > 0
                    ? t("admin-margin.loss-count", {
                        count: row.loss_requests,
                      })
                    : undefined
                }
              >
                {yuan(row.loss)}
              </TableCell>
              <TableCell
                className={cn(
                  "text-right font-medium",
                  row.margin < 0 && "text-red-600 dark:text-red-400",
                )}
              >
                {yuan(row.margin)}
              </TableCell>
              <TableCell className={`text-right`}>{percent(row)}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}

// GiftTable: discounts (card bonus points, agent codes), no money came in
// for them (19.68). Points given away for free are losses instead (sign-up
// 19.81, the others 19.91).
function GiftTable({ gifts }: { gifts: GiftRow[] }) {
  const { t } = useTranslation();
  return (
    <div className={`flex flex-col gap-2 rounded-md border p-3`}>
      <div className={`text-sm font-medium`}>
        {t("admin-margin.gift-title")}
      </div>
      {gifts.length === 0 ? (
        <p className={`text-sm text-muted-foreground`}>
          {t("admin-margin.gift-none")}
        </p>
      ) : (
        <div className={`overflow-x-auto`}>
          <Table>
            <TableHeader>
              <TableRow className={`select-none whitespace-nowrap`}>
                <TableHead>{t("admin-margin.loss-kind")}</TableHead>
                <TableHead className={`text-right`}>
                  {t("admin-margin.gift-count")}
                </TableHead>
                <TableHead className={`text-right`}>
                  {t("admin-margin.points")}
                </TableHead>
                <TableHead className={`text-right`}>
                  {t("admin-margin.gift-value")}
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {gifts.map((g) => (
                <TableRow key={g.kind}>
                  <TableCell className={`font-medium`}>
                    <div className={`whitespace-nowrap`}>
                      {t(`admin-margin.gift-${g.kind}`, {
                        defaultValue: g.kind,
                      })}
                    </div>
                  </TableCell>
                  <TableCell className={`text-right tabular-nums`}>
                    {g.count}
                  </TableCell>
                  <TableCell className={`text-right tabular-nums`}>
                    {g.points}
                  </TableCell>
                  <TableCell className={`text-right tabular-nums`}>
                    {yuan(g.value)}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}
      <p className={`text-xs text-muted-foreground`}>
        {t("admin-margin.gift-note")}
      </p>
    </div>
  );
}

// LossTable: upstream cost nobody was charged for, by kind (19.63).
function LossTable({ losses }: { losses: LossRow[] }) {
  const { t } = useTranslation();
  return (
    <div className={`flex flex-col gap-2 rounded-md border p-3`}>
      <div className={`text-sm font-medium`}>
        {t("admin-margin.loss-title")}
      </div>
      {losses.length === 0 ? (
        <p className={`text-sm text-muted-foreground`}>
          {t("admin-margin.loss-none")}
        </p>
      ) : (
        <div className={`overflow-x-auto`}>
          <Table>
            <TableHeader>
              <TableRow className={`select-none whitespace-nowrap`}>
                <TableHead>{t("admin-margin.loss-kind")}</TableHead>
                <TableHead>{t("admin-margin.loss-what")}</TableHead>
                <TableHead>{t("admin-margin.model")}</TableHead>
                <TableHead className={`text-right`}>
                  {t("admin-margin.requests")}
                </TableHead>
                <TableHead className={`text-right`}>
                  {t("admin-margin.cost")}
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {losses.map((l) => (
                <TableRow key={l.kind}>
                  <TableCell className={`whitespace-nowrap font-medium`}>
                    {t(`admin-margin.loss-${l.kind}`, { defaultValue: l.kind })}
                  </TableCell>
                  <TableCell
                    className={`min-w-[10rem] max-w-[16rem] text-xs text-muted-foreground`}
                  >
                    {t(`admin-margin.loss-${l.kind}-desc`, {
                      defaultValue: "",
                    })}
                    {l.kind === "signup" && (
                      <div className={`mt-1`}>
                        {t("admin-margin.loss-signup-used", {
                          given: l.given ?? 0,
                          accounts: l.accounts ?? 0,
                          points: l.points ?? 0,
                        })}
                      </div>
                    )}
                    {/* 19.91: the other free gifts, used or not */}
                    {l.kind === "gift" && (
                      <div className={`mt-1`}>
                        {t("admin-margin.loss-gift-used", {
                          given: l.given ?? 0,
                          givenPoints: l.given_points ?? 0,
                          accounts: l.accounts ?? 0,
                          points: l.points ?? 0,
                        })}
                      </div>
                    )}
                  </TableCell>
                  <TableCell className={`text-xs`}>
                    {(l.models ?? []).map((m) => (
                      <div
                        key={m.model + (m.reason ?? "")}
                        className={`flex flex-row items-start justify-between gap-3 py-0.5`}
                      >
                        <div className={`flex flex-col`}>
                          <span className={`font-mono whitespace-nowrap`}>
                            {m.model || "—"}
                          </span>
                          {m.reason && (
                            <span className={`text-muted-foreground`}>
                              {t(`admin-margin.reason-${m.reason}`, {
                                defaultValue: m.reason,
                              })}
                            </span>
                          )}
                        </div>
                        <span
                          className={`whitespace-nowrap tabular-nums text-muted-foreground`}
                        >
                          {m.requests} · {yuan(m.cost)}
                        </span>
                      </div>
                    ))}
                  </TableCell>
                  <TableCell className={`text-right tabular-nums`}>
                    {l.requests}
                  </TableCell>
                  <TableCell className={`text-right tabular-nums`}>
                    {yuan(l.cost)}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}
      <p className={`text-xs text-muted-foreground`}>
        {t("admin-margin.loss-unknown")}
      </p>
    </div>
  );
}

// FixedCostBox (19.92): costs the site pays whatever it sells (domain,
// server...), kept on the server and spread over the report's days.
function FixedCostBox({
  rows,
  days,
  share,
  onChange,
}: {
  rows: FixedCostRow[];
  days: number;
  share: string; // header of this period's column (19.95)
  onChange: () => void;
}) {
  const { t } = useTranslation();
  const [list, setList] = useState<FixedCost[]>([]);
  const [dirty, setDirty] = useState(false);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    void (async () => {
      const resp = await listFixedCosts();
      if (resp.status && resp.data) setList(resp.data);
    })();
  }, []);

  const update = (i: number, patch: Partial<FixedCost>) => {
    setList(list.map((c, j) => (j === i ? { ...c, ...patch } : c)));
    setDirty(true);
  };

  const save = async () => {
    setSaving(true);
    const resp = await saveFixedCosts(
      list.map((c) => ({ ...c, amount: Number(c.amount) || 0 })),
    );
    setSaving(false);
    if (!resp.status) {
      toast.error(resp.error || "error");
      return;
    }
    setList(resp.data ?? []);
    setDirty(false);
    toast.success(t("admin-margin.fixed-saved"));
    onChange();
  };

  const select = `h-9 rounded-md border bg-background px-2 text-sm`;
  return (
    <div className={`flex flex-col gap-2 rounded-md border p-3`}>
      <div className={`flex flex-row items-center gap-2 text-sm font-medium`}>
        <Server className={`h-4 w-4`} />
        {t("admin-margin.fixed-title")}
      </div>
      <p className={`text-xs text-muted-foreground`}>
        {t("admin-margin.fixed-desc", { days })}
        {t("admin-margin.fixed-desc-month")}
      </p>
      <div className={`overflow-x-auto`}>
        <Table>
          <TableHeader>
            <TableRow className={`select-none whitespace-nowrap`}>
              <TableHead>{t("admin-margin.fixed-name")}</TableHead>
              <TableHead>{t("admin-margin.fixed-amount")}</TableHead>
              <TableHead>{t("admin-margin.fixed-period")}</TableHead>
              <TableHead className={`text-right`}>
                {t("admin-margin.fixed-monthly")}
              </TableHead>
              <TableHead className={`text-right`}>{share}</TableHead>
              <TableHead />
            </TableRow>
          </TableHeader>
          <TableBody>
            {list.map((c, i) => (
              <TableRow key={i}>
                <TableCell className={`min-w-[8rem]`}>
                  <Input
                    value={c.name}
                    maxLength={40}
                    aria-label={t("admin-margin.fixed-name")}
                    onChange={(e) => update(i, { name: e.target.value })}
                  />
                </TableCell>
                <TableCell>
                  <div className={`flex flex-row gap-1`}>
                    <Input
                      className={`w-24`}
                      type={`number`}
                      min={0}
                      step={`0.01`}
                      value={c.amount}
                      aria-label={t("admin-margin.fixed-amount")}
                      onChange={(e) =>
                        update(i, {
                          amount: e.target.value as unknown as number,
                        })
                      }
                    />
                    <select
                      className={select}
                      value={c.currency}
                      aria-label={t("admin-margin.fixed-currency")}
                      onChange={(e) =>
                        update(i, {
                          currency: e.target.value as FixedCost["currency"],
                        })
                      }
                    >
                      <option value={`CNY`}>
                        {t("admin-margin.fixed-cny")}
                      </option>
                      <option value={`USD`}>
                        {t("admin-margin.fixed-usd")}
                      </option>
                    </select>
                  </div>
                </TableCell>
                <TableCell>
                  <select
                    className={select}
                    value={c.period}
                    aria-label={t("admin-margin.fixed-period")}
                    onChange={(e) =>
                      update(i, {
                        period: e.target.value as FixedCost["period"],
                      })
                    }
                  >
                    <option value={`month`}>
                      {t("admin-margin.fixed-month")}
                    </option>
                    <option value={`year`}>
                      {t("admin-margin.fixed-year")}
                    </option>
                  </select>
                </TableCell>
                <TableCell className={`text-right tabular-nums`}>
                  {!dirty && rows[i] ? yuan(rows[i].monthly) : "—"}
                </TableCell>
                <TableCell className={`text-right tabular-nums`}>
                  {!dirty && rows[i] ? yuan(rows[i].cost) : "—"}
                </TableCell>
                <TableCell className={`text-right`}>
                  <Button
                    size={`icon`}
                    variant={`ghost`}
                    aria-label={t("admin-margin.fixed-delete")}
                    title={t("admin-margin.fixed-delete")}
                    onClick={() => {
                      setList(list.filter((_, j) => j !== i));
                      setDirty(true);
                    }}
                  >
                    <Trash2 className={`h-4 w-4`} />
                  </Button>
                </TableCell>
              </TableRow>
            ))}
            {list.length === 0 && (
              <TableRow>
                <TableCell
                  colSpan={6}
                  className={`text-center text-sm text-muted-foreground`}
                >
                  {t("admin-margin.fixed-none")}
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </div>
      <div className={`flex flex-row flex-wrap items-center gap-2`}>
        <Button
          size={`sm`}
          variant={`outline`}
          onClick={() => {
            setList([
              ...list,
              { name: "", amount: 0, currency: "CNY", period: "month" },
            ]);
            setDirty(true);
          }}
        >
          <Plus className={`mr-1 h-4 w-4`} />
          {t("admin-margin.fixed-add")}
        </Button>
        <Button size={`sm`} disabled={!dirty || saving} onClick={save}>
          {saving && <Loader2 className={`mr-1 h-4 w-4 animate-spin`} />}
          {t("admin-margin.fixed-save")}
        </Button>
        {dirty && (
          <span className={`text-xs text-muted-foreground`}>
            {t("admin-margin.fixed-unsaved")}
          </span>
        )}
      </div>
    </div>
  );
}

function today(): string {
  const d = new Date();
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

// ManualGiftBox (19.83): record points the owner gave by hand (after-sales
// and the like); since 19.91 only their upstream cost counts, when they are
// used. It does not change any balance.
function ManualGiftBox({
  days,
  month,
  yuanPerPoint,
  costPerPoint,
  onChange,
}: {
  days: number;
  month: string; // a calendar month, or "" (19.95)
  yuanPerPoint: number;
  costPerPoint: number; // upstream cost of a point at the usual rate (19.91)
  onChange: () => void;
}) {
  const { t } = useTranslation();
  const [user, setUser] = useState("");
  const [points, setPoints] = useState("");
  const [date, setDate] = useState(today);
  const [note, setNote] = useState("");
  const [saving, setSaving] = useState(false);
  const [list, setList] = useState<ManualGift[]>([]);

  const refresh = async () => {
    const resp = await listManualGifts(days, month);
    if (resp.status && resp.data) setList(resp.data);
  };

  useEffect(() => {
    void refresh();
  }, [days, month]);

  const save = async () => {
    const value = Number(points);
    if (!user.trim() || !(value > 0)) {
      toast.error(t("admin-margin.manual-need"));
      return;
    }
    setSaving(true);
    const resp = await createManualGift({
      user: user.trim(),
      points: value,
      date,
      note,
    });
    setSaving(false);
    if (!resp.status || !resp.data) {
      toast.error(resp.error || "error");
      return;
    }
    toast.success(
      t("admin-margin.manual-saved", {
        user: resp.data.username,
        points: resp.data.points,
      }),
    );
    setUser("");
    setPoints("");
    setNote("");
    setDate(today());
    await refresh();
    onChange();
  };

  const remove = async (gift: ManualGift) => {
    if (
      !window.confirm(
        t("admin-margin.manual-delete-confirm", {
          user: gift.username || gift.user_id,
          points: gift.points,
        }),
      )
    )
      return;
    const resp = await deleteManualGift(gift.id);
    if (!resp.status) {
      toast.error(resp.error || "error");
      return;
    }
    await refresh();
    onChange();
  };

  return (
    <div className={`flex flex-col gap-3 rounded-md border p-3`}>
      <div className={`flex flex-row items-center gap-1.5 text-sm font-medium`}>
        <Gift className={`h-4 w-4`} />
        {t("admin-margin.manual-title")}
      </div>
      <p className={`text-xs text-muted-foreground`}>
        {t("admin-margin.manual-desc")}
      </p>
      <div
        className={`grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-[1.2fr_0.8fr_0.9fr_1.6fr_auto]`}
      >
        <div className={`flex flex-col gap-1`}>
          <Label className={`text-xs`}>{t("admin-margin.manual-user")}</Label>
          <Input
            value={user}
            placeholder={t("admin-margin.manual-user-placeholder")}
            onChange={(e) => setUser(e.target.value)}
          />
        </div>
        <div className={`flex flex-col gap-1`}>
          <Label className={`text-xs`}>{t("admin-margin.manual-points")}</Label>
          <Input
            type={`number`}
            inputMode={`decimal`}
            min={0}
            value={points}
            placeholder={`720`}
            onChange={(e) => setPoints(e.target.value)}
          />
        </div>
        <div className={`flex flex-col gap-1`}>
          <Label className={`text-xs`}>{t("admin-margin.manual-date")}</Label>
          <Input
            type={`date`}
            value={date}
            max={today()}
            onChange={(e) => setDate(e.target.value)}
          />
        </div>
        <div className={`flex flex-col gap-1`}>
          <Label className={`text-xs`}>{t("admin-margin.manual-note")}</Label>
          <Input
            value={note}
            maxLength={100}
            placeholder={t("admin-margin.manual-note-placeholder")}
            onChange={(e) => setNote(e.target.value)}
          />
        </div>
        <div className={`flex flex-col justify-end`}>
          <Button onClick={save} disabled={saving}>
            {saving && <Loader2 className={`mr-1 h-4 w-4 animate-spin`} />}
            {t("admin-margin.manual-save")}
          </Button>
        </div>
      </div>
      {Number(points) > 0 && (
        <p className={`text-xs text-muted-foreground`}>
          {t("admin-margin.manual-value", {
            value: yuan(Number(points) * yuanPerPoint),
            cost: yuan(Number(points) * costPerPoint),
          })}
        </p>
      )}
      {list.length > 0 && (
        <div className={`overflow-x-auto`}>
          <Table>
            <TableHeader>
              <TableRow className={`select-none whitespace-nowrap`}>
                <TableHead>{t("admin-margin.manual-date")}</TableHead>
                <TableHead>{t("admin-margin.manual-user")}</TableHead>
                <TableHead className={`text-right`}>
                  {t("admin-margin.manual-points")}
                </TableHead>
                <TableHead className={`text-right`}>
                  {t("admin-margin.gift-value")}
                </TableHead>
                <TableHead>{t("admin-margin.manual-note")}</TableHead>
                <TableHead />
              </TableRow>
            </TableHeader>
            <TableBody>
              {list.map((g) => (
                <TableRow key={g.id}>
                  <TableCell className={`whitespace-nowrap text-xs`}>
                    {g.date}
                  </TableCell>
                  <TableCell className={`whitespace-nowrap`}>
                    {g.username || g.user_id}
                  </TableCell>
                  <TableCell className={`text-right tabular-nums`}>
                    {g.points}
                  </TableCell>
                  <TableCell className={`text-right tabular-nums`}>
                    {yuan(g.points * yuanPerPoint)}
                  </TableCell>
                  <TableCell
                    className={`min-w-[8rem] text-xs text-muted-foreground`}
                  >
                    {g.note || "—"}
                  </TableCell>
                  <TableCell className={`text-right`}>
                    <Button
                      size={`icon`}
                      variant={`ghost`}
                      className={`h-7 w-7`}
                      title={t("admin-margin.manual-delete")}
                      aria-label={t("admin-margin.manual-delete")}
                      onClick={() => remove(g)}
                    >
                      <Trash2 className={`h-3.5 w-3.5`} />
                    </Button>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}
    </div>
  );
}

function Margin() {
  const { t } = useTranslation();
  const [params, setParams] = useState<MarginParams>(loadParams);
  const [report, setReport] = useState<MarginReport | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const [byDay, setByDay] = useState(false);

  const load = async (p: MarginParams) => {
    setLoading(true);
    const resp = await getMarginReport(p);
    setLoading(false);
    if (resp.status && resp.data) {
      setReport(resp.data);
      setError("");
      // a month kept from before that can no longer be shown: the days
      if ((resp.data.params.month ?? "") !== (p.month ?? "")) {
        p = { ...p, month: resp.data.params.month ?? "" };
        setParams(p);
      }
      try {
        localStorage.setItem(storeKey, JSON.stringify(p));
      } catch {
        // not kept
      }
    } else setError(resp.error ?? "error");
  };

  useEffect(() => {
    void load(params);
  }, []);

  const field = (
    key: Exclude<keyof MarginParams, "admin">,
    label: string,
    step: string,
  ) => (
    <div className={`flex flex-col gap-1`}>
      <Label className={`text-xs`}>{label}</Label>
      <Input
        type={`number`}
        step={step}
        value={params[key]}
        className={`h-8 w-28`}
        onChange={(e) =>
          setParams({ ...params, [key]: Number(e.target.value) })
        }
      />
    </div>
  );

  const total = report?.total;

  return (
    <div className={cn("user-interface", mobile && "mobile")}>
      <Card className={`admin-card`}>
        <CardHeader className={`select-none`}>
          <CardTitle>{t("admin-margin.title")}</CardTitle>
          <CardDescription className={`whitespace-pre-line`}>
            {t("admin-margin.desc")}
          </CardDescription>
        </CardHeader>
        <CardContent className={`flex flex-col gap-4`}>
          <div className={`flex flex-row flex-wrap items-end gap-3`}>
            <div className={`flex flex-col gap-1`}>
              <Label className={`text-xs`}>{t("admin-margin.days")}</Label>
              <div className={`flex flex-row gap-1`}>
                {[7, 30, 90].map((days) => (
                  <Button
                    key={days}
                    size={`sm`}
                    variant={
                      !params.month && params.days === days
                        ? `default`
                        : `outline`
                    }
                    onClick={() => {
                      const next = { ...params, days, month: "" };
                      setParams(next);
                      void load(next);
                    }}
                  >
                    {t("admin-margin.days-n", { days })}
                  </Button>
                ))}
              </div>
            </div>
            {/* 19.95: calendar months, this one and the two before it */}
            {(report?.available_months ?? []).length > 0 && (
              <div className={`flex flex-col gap-1`}>
                <Label className={`text-xs`}>
                  {t("admin-margin.by-month")}
                </Label>
                <div className={`flex flex-row gap-1`}>
                  {(report?.available_months ?? []).map((month, i) => (
                    <Button
                      key={month}
                      size={`sm`}
                      variant={params.month === month ? `default` : `outline`}
                      onClick={() => {
                        const next = { ...params, month };
                        setParams(next);
                        void load(next);
                      }}
                    >
                      {i === 0
                        ? t("admin-margin.month-this")
                        : t("admin-margin.month-n", {
                            year: month.slice(0, 4),
                            month: Number(month.slice(5)),
                          })}
                    </Button>
                  ))}
                </div>
              </div>
            )}
            <div className={`flex flex-col gap-1`}>
              <Label className={`text-xs`} title={t("admin-margin.admin-tip")}>
                {t("admin-margin.admin-mode")}
              </Label>
              <div className={`flex flex-row gap-1`}>
                {(["cost", "exclude", "include"] as const).map((mode) => (
                  <Button
                    key={mode}
                    size={`sm`}
                    variant={params.admin === mode ? `default` : `outline`}
                    title={t("admin-margin.admin-tip")}
                    onClick={() => {
                      const next = { ...params, admin: mode };
                      setParams(next);
                      void load(next);
                    }}
                  >
                    {t(`admin-margin.admin-${mode}`)}
                  </Button>
                ))}
              </div>
            </div>
            {field("yuan_per_point", t("admin-margin.yuan-per-point"), "0.001")}
            {field("points_per_usd", t("admin-margin.points-per-usd"), "0.1")}
            {field("cost_per_usd", t("admin-margin.cost-per-usd"), "0.01")}
            {field("fee_percent", t("admin-margin.fee-percent"), "0.1")}
            <Button size={`sm`} onClick={() => load(params)}>
              {loading ? (
                <Loader2 className={`mr-1 h-4 w-4 animate-spin`} />
              ) : (
                <RotateCw className={`mr-1 h-4 w-4`} />
              )}
              {t("admin-margin.refresh")}
            </Button>
            <Button
              size={`sm`}
              variant={`ghost`}
              onClick={() => {
                setParams(defaultMarginParams);
                void load(defaultMarginParams);
              }}
            >
              {t("admin-margin.reset")}
            </Button>
          </div>

          {error && <p className={`text-sm text-destructive`}>{error}</p>}
          {report?.from && report?.to && (
            <p className={`text-xs text-muted-foreground`}>
              {t("admin-margin.period", {
                from: report.from,
                to: report.to,
                days: report.params.days,
              })}
              {report.incomplete && (
                <span className={`text-destructive`}>
                  {t("admin-margin.period-incomplete")}
                </span>
              )}
            </p>
          )}

          {report && total && (
            <>
              <div className={`grid grid-cols-2 gap-2 sm:grid-cols-4`}>
                {/* 19.90: the first tile is the real income, gifts and
                    abnormal loss already taken off */}
                <Tile
                  label={t("admin-margin.net-revenue")}
                  value={yuan(netRevenue(total))}
                  hint={
                    t("admin-margin.net-revenue-hint", {
                      revenue: yuan(total.revenue),
                      gift: yuan(total.gift ?? 0),
                      loss: yuan(total.loss),
                    }) +
                    t("admin-margin.points-hint", {
                      points: total.points,
                    }) +
                    ((total.gift_points ?? 0) > 0
                      ? t("admin-margin.points-gift-hint", {
                          points: total.gift_points,
                        })
                      : "")
                  }
                />
                <Tile
                  label={t("admin-margin.cost")}
                  value={yuan(total.cost)}
                  hint={
                    total.test_cost > 0
                      ? t("admin-margin.test-cost-hint", {
                          cost: yuan(total.test_cost),
                          count: total.test_requests,
                        })
                      : undefined
                  }
                />
                <Tile
                  label={t("admin-margin.loss")}
                  value={yuan(total.loss)}
                  hint={
                    t("admin-margin.loss-count", {
                      count: total.loss_requests,
                    }) + (total.loss > 0 ? t("admin-margin.deducted") : "")
                  }
                  tone={total.loss > 0 ? "bad" : undefined}
                />
                <Tile
                  label={t("admin-margin.gift")}
                  value={yuan(total.gift ?? 0)}
                  hint={
                    t("admin-margin.gift-hint", {
                      count: (report.gifts ?? []).reduce(
                        (n, g) => n + g.count,
                        0,
                      ),
                    }) +
                    ((total.gift ?? 0) > 0 ? t("admin-margin.deducted") : "")
                  }
                  tone={(total.gift ?? 0) > 0 ? "bad" : undefined}
                />
                <Tile label={t("admin-margin.fee")} value={yuan(total.fee)} />
                <Tile
                  label={t("admin-margin.margin")}
                  value={yuan(total.margin)}
                  hint={t("admin-margin.margin-rate", {
                    rate: realPercent(total),
                  })}
                  tone={total.margin >= 0 ? "good" : "bad"}
                />
                {/* 19.92: margin less the fixed costs (domain, server) */}
                <Tile
                  label={t("admin-margin.net")}
                  value={yuan(report.net ?? total.margin)}
                  hint={
                    report.params.month
                      ? t("admin-margin.net-hint-month", {
                          fixed: yuan(report.fixed_cost ?? 0),
                          monthly: yuan(report.fixed_monthly ?? 0),
                          share: monthShare(t, report),
                        })
                      : t("admin-margin.net-hint", {
                          fixed: yuan(report.fixed_cost ?? 0),
                          monthly: yuan(report.fixed_monthly ?? 0),
                          days: report.params.days,
                        })
                  }
                  tone={(report.net ?? total.margin) >= 0 ? "good" : "bad"}
                />
                <Tile
                  label={t("admin-margin.cash")}
                  value={yuan(report.paid - report.refunded)}
                  hint={
                    t("admin-margin.cash-hint", {
                      paid: yuan(report.paid),
                      refunded: yuan(report.refunded),
                    }) +
                    (report.params.admin !== "include"
                      ? t("admin-margin.cash-no-admin")
                      : "")
                  }
                />
              </div>

              {/* 19.90: the margin worked out with this period's numbers */}
              <p className={`text-xs text-muted-foreground`}>
                {t("admin-margin.formula-line", {
                  net: yuan(netRevenue(total)),
                  fee: yuan(total.fee),
                  cost: yuan(total.cost),
                  margin: yuan(total.margin),
                })}
                {t("admin-margin.formula-net", {
                  margin: yuan(total.margin),
                  fixed: yuan(report.fixed_cost ?? 0),
                  net: yuan(report.net ?? total.margin),
                })}
              </p>
              {(report.excluded?.accounts ?? 0) > 0 && (
                <p className={`text-xs text-muted-foreground`}>
                  {t("admin-margin.excluded-line", {
                    count: report.excluded?.accounts ?? 0,
                    requests: report.excluded?.requests ?? 0,
                    cost: yuan(report.excluded?.cost ?? 0),
                  })}
                </p>
              )}
              {/* 19.87: what the first tile means (it can exceed the money
                  received) */}
              <p className={`text-xs text-muted-foreground`}>
                {t("admin-margin.revenue-hint")}
              </p>
              {/* 19.90: models with a price of their own are costed at it */}
              {(report.rates ?? []).length > 0 && (
                <p className={`text-xs text-muted-foreground`}>
                  {t("admin-margin.rate-hint", {
                    models: (report.rates ?? [])
                      .map((r) =>
                        t("admin-margin.rate-item", {
                          model: r.model,
                          points: r.points_per_usd,
                          yuan: (
                            r.points_per_usd * report.params.yuan_per_point
                          ).toFixed(2),
                        }),
                      )
                      .join(t("admin-margin.rate-sep")),
                    usual: report.params.points_per_usd,
                  })}
                </p>
              )}

              <LossTable losses={report.losses} />
              <GiftTable gifts={report.gifts ?? []} />
              <FixedCostBox
                rows={report.fixed ?? []}
                days={report.params.days}
                share={
                  report.params.month
                    ? t("admin-margin.fixed-share-month", {
                        share: monthShare(t, report),
                      })
                    : t("admin-margin.fixed-share", {
                        days: report.params.days,
                      })
                }
                onChange={() => void load(params)}
              />
              <ManualGiftBox
                days={report.params.days}
                month={report.params.month ?? ""}
                yuanPerPoint={report.params.yuan_per_point}
                costPerPoint={
                  report.params.points_per_usd > 0
                    ? report.params.cost_per_usd / report.params.points_per_usd
                    : 0
                }
                onChange={() => void load(params)}
              />

              <div className={`flex flex-row gap-1`}>
                <Button
                  size={`sm`}
                  variant={!byDay ? `default` : `outline`}
                  onClick={() => setByDay(false)}
                >
                  {t("admin-margin.by-model")}
                </Button>
                <Button
                  size={`sm`}
                  variant={byDay ? `default` : `outline`}
                  onClick={() => setByDay(true)}
                >
                  {t("admin-margin.by-day")}
                </Button>
              </div>
              <MarginTable
                rows={byDay ? report.rows : report.models}
                byDay={byDay}
              />
            </>
          )}
        </CardContent>
      </Card>
    </div>
  );
}

export default Margin;
