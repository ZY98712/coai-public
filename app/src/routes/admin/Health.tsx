import { useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { Loader2, PlayCircle, RotateCw } from "lucide-react";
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
import { Switch } from "@/components/ui/switch.tsx";
import { toast } from "sonner";
import { cn } from "@/components/ui/lib/utils.ts";
import { mobile } from "@/utils/device.ts";
import {
  getHealth,
  getProbe,
  HealthResponse,
  HealthRow,
  ProbeState,
  runProbe,
  saveProbe,
} from "@/admin/api/health.ts";
import ServerTime from "@/components/ServerTime.tsx";
import { useServerTime } from "@/utils/time.ts";

// 线路状态 (19.80): how each model and line did by hour (kept 30 days),
// and the scheduled line check (off by default; it costs a little).

const periods = [1, 6, 24, 168];

function successRate(r: { ok: number; fail: number }): number {
  const total = r.ok + r.fail;
  return total === 0 ? 1 : r.ok / total;
}

function RateBadge({ ok, fail }: { ok: number; fail: number }) {
  const rate = successRate({ ok, fail });
  return (
    <span
      className={cn(
        "rounded-md px-1.5 py-0.5 text-xs font-medium",
        rate >= 0.98
          ? "bg-emerald-500/15 text-emerald-700 dark:text-emerald-400"
          : rate >= 0.9
          ? "bg-amber-500/15 text-amber-700 dark:text-amber-400"
          : "bg-red-500/15 text-red-600 dark:text-red-400",
      )}
    >
      {(rate * 100).toFixed(rate >= 0.999 || rate === 0 ? 0 : 1)}%
    </span>
  );
}

function OutcomeTable({
  rows,
  nameHead,
}: {
  rows: HealthRow[];
  nameHead: string;
}) {
  const { t } = useTranslation();
  if (rows.length === 0)
    return (
      <p className={`text-sm text-muted-foreground`}>
        {t("admin-health.empty")}
      </p>
    );
  return (
    <div className={`w-full overflow-x-auto`}>
      <Table className={`min-w-[640px]`}>
        <TableHeader>
          <TableRow>
            <TableHead>{nameHead}</TableHead>
            <TableHead className={`text-right`}>
              {t("admin-health.requests")}
            </TableHead>
            <TableHead className={`text-right`}>
              {t("admin-health.failed")}
            </TableHead>
            <TableHead>{t("admin-health.rate")}</TableHead>
            <TableHead>{t("admin-health.last-fail")}</TableHead>
            <TableHead>{t("admin-health.top-error")}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((r) => (
            <TableRow key={r.kind + r.name}>
              <TableCell className={`text-sm break-all`}>{r.name}</TableCell>
              <TableCell className={`text-right`}>{r.ok + r.fail}</TableCell>
              <TableCell className={`text-right`}>{r.fail}</TableCell>
              <TableCell>
                <RateBadge ok={r.ok} fail={r.fail} />
              </TableCell>
              <TableCell className={`text-xs whitespace-nowrap`}>
                {r.last_fail ? r.last_fail.slice(5, 16) : "—"}
              </TableCell>
              <TableCell
                className={`max-w-[360px] text-xs text-muted-foreground break-all`}
                title={r.top_errors
                  .map((e) => `${e.count}× ${e.message}`)
                  .join("\n")}
              >
                {r.top_errors[0]
                  ? `${r.top_errors[0].count}× ${r.top_errors[0].message}`
                  : "—"}
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  );
}

function ProbeCard() {
  const { t } = useTranslation();
  const { format: time } = useServerTime();
  const [state, setState] = useState<ProbeState | null>(null);
  const [interval, setIntervalValue] = useState("15");
  const [running, setRunning] = useState(false);

  const apply = (s: ProbeState) => {
    if (!s.status) {
      toast.error(t("admin-health.probe-failed"), { description: s.error });
      return;
    }
    setState(s);
    if (s.config) setIntervalValue(String(s.config.interval));
  };
  useEffect(() => {
    getProbe().then(apply);
  }, []);

  if (!state?.config) return <Loader2 className={`h-4 w-4 animate-spin`} />;
  const config = state.config;

  const save = async (enabled: boolean) =>
    apply(await saveProbe({ enabled, interval: parseInt(interval) || 15 }));
  const run = async () => {
    setRunning(true);
    apply(await runProbe());
    setRunning(false);
  };

  return (
    <div className={`flex flex-col space-y-4`}>
      <p className={`text-sm text-muted-foreground leading-6`}>
        {t("admin-health.probe-tip")}
      </p>
      <div className={`flex flex-row flex-wrap items-center gap-4`}>
        <div className={`flex items-center gap-2`}>
          <Switch checked={config.enabled} onCheckedChange={save} />
          <Label>{t("admin-health.probe-enabled")}</Label>
        </div>
        <div className={`flex items-center gap-2`}>
          <Label className={`whitespace-nowrap`}>
            {t("admin-health.probe-interval")}
          </Label>
          <Input
            className={`w-20`}
            type={`number`}
            min={5}
            value={interval}
            onChange={(e) => setIntervalValue(e.target.value)}
            onBlur={() => save(config.enabled)}
          />
        </div>
        <Button
          variant={`outline`}
          size={`sm`}
          onClick={run}
          disabled={running}
        >
          {running ? (
            <Loader2 className={`h-4 w-4 mr-1.5 animate-spin`} />
          ) : (
            <PlayCircle className={`h-4 w-4 mr-1.5`} />
          )}
          {t("admin-health.probe-run")}
        </Button>
      </div>
      <p className={`text-xs text-muted-foreground`}>
        {t("admin-health.probe-stats", {
          last: time(state.last_run) || t("admin-health.probe-never"),
          cost: (state.cost_24h ?? 0).toFixed(4),
          yuan: ((state.cost_24h ?? 0) / 10).toFixed(3),
        })}
      </p>
      {(state.results ?? []).length > 0 && (
        <div className={`w-full overflow-x-auto`}>
          <Table className={`min-w-[600px]`}>
            <TableHeader>
              <TableRow>
                <TableHead>{t("admin-health.channel")}</TableHead>
                <TableHead>{t("admin-health.model")}</TableHead>
                <TableHead>{t("admin-health.result")}</TableHead>
                <TableHead className={`text-right`}>
                  {t("admin-health.latency")}
                </TableHead>
                <TableHead>{t("admin-health.time")}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {(state.results ?? []).map((r) => (
                <TableRow key={r.channel}>
                  <TableCell className={`text-sm`}>{r.channel}</TableCell>
                  <TableCell className={`text-xs`}>{r.model || "—"}</TableCell>
                  <TableCell className={`text-xs max-w-[320px] break-all`}>
                    {r.ok ? (
                      <span
                        className={`text-emerald-600 dark:text-emerald-400`}
                      >
                        {r.error || t("admin-health.ok")}
                      </span>
                    ) : (
                      <span className={`text-red-600 dark:text-red-400`}>
                        {t("admin-health.fails", { count: r.fails })}: {r.error}
                      </span>
                    )}
                  </TableCell>
                  <TableCell className={`text-right text-xs`}>
                    {r.latency_ms} ms
                  </TableCell>
                  <TableCell className={`text-xs whitespace-nowrap`}>
                    <ServerTime value={r.at} year={false} />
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

function Health() {
  const { t } = useTranslation();
  const [hours, setHours] = useState(24);
  const [data, setData] = useState<HealthResponse | null>(null);
  const [loading, setLoading] = useState(false);

  const load = async () => {
    setLoading(true);
    const resp = await getHealth(hours);
    setLoading(false);
    if (!resp.status)
      toast.error(t("admin-health.load-failed"), { description: resp.error });
    setData(resp);
  };
  useEffect(() => {
    load();
  }, [hours]);

  const rows = data?.rows ?? [];
  const models = useMemo(() => rows.filter((r) => r.kind === "model"), [rows]);
  const channels = useMemo(
    () => rows.filter((r) => r.kind === "channel"),
    [rows],
  );
  const totals = useMemo(
    () =>
      models.reduce(
        (acc, r) => ({ ok: acc.ok + r.ok, fail: acc.fail + r.fail }),
        {
          ok: 0,
          fail: 0,
        },
      ),
    [models],
  );
  const series = data?.series ?? [];
  const peak = Math.max(1, ...series.map((p) => p.ok + p.fail));

  return (
    <div className={cn("user-interface", mobile && "mobile")}>
      <Card className={`admin-card`}>
        <CardHeader className={`select-none`}>
          <CardTitle>{t("admin-health.title")}</CardTitle>
          <CardDescription>{t("admin-health.desc")}</CardDescription>
        </CardHeader>
        <CardContent className={`flex flex-col space-y-5`}>
          <div className={`flex flex-row flex-wrap items-center gap-2`}>
            {periods.map((h) => (
              <Button
                key={h}
                size={`sm`}
                variant={hours === h ? "default" : "outline"}
                onClick={() => setHours(h)}
              >
                {t(`admin-health.period-${h}`)}
              </Button>
            ))}
            <Button
              variant={`ghost`}
              size={`icon`}
              className={`ml-auto`}
              onClick={load}
              aria-label={t("admin-health.refresh")}
            >
              <RotateCw className={cn("h-4 w-4", loading && "animate-spin")} />
            </Button>
          </div>
          <div className={`grid grid-cols-3 gap-3`}>
            <div className={`rounded-lg border bg-muted/30 p-3`}>
              <div className={`text-xs text-muted-foreground`}>
                {t("admin-health.requests")}
              </div>
              <div className={`text-lg font-semibold`}>
                {totals.ok + totals.fail}
              </div>
            </div>
            <div className={`rounded-lg border bg-muted/30 p-3`}>
              <div className={`text-xs text-muted-foreground`}>
                {t("admin-health.failed")}
              </div>
              <div className={`text-lg font-semibold`}>{totals.fail}</div>
            </div>
            <div className={`rounded-lg border bg-muted/30 p-3`}>
              <div className={`text-xs text-muted-foreground`}>
                {t("admin-health.rate")}
              </div>
              <div className={`text-lg font-semibold`}>
                <RateBadge ok={totals.ok} fail={totals.fail} />
              </div>
            </div>
          </div>
          {series.length > 1 && (
            <div>
              <div className={`text-xs text-muted-foreground mb-1`}>
                {t("admin-health.by-hour")}
              </div>
              <div
                className={`flex h-16 items-end gap-[2px]`}
                aria-label={t("admin-health.by-hour")}
              >
                {series.map((p) => (
                  <div
                    key={p.hour}
                    className={`flex flex-1 flex-col justify-end`}
                    title={`${p.hour.slice(5, 16)}  ${t(
                      "admin-health.requests",
                    )} ${p.ok + p.fail}，${t("admin-health.failed")} ${p.fail}`}
                  >
                    <div
                      className={`bg-red-500/80`}
                      style={{ height: `${(p.fail / peak) * 64}px` }}
                    />
                    <div
                      className={`bg-primary/60`}
                      style={{ height: `${(p.ok / peak) * 64}px` }}
                    />
                  </div>
                ))}
              </div>
            </div>
          )}
          <div>
            <div className={`font-medium text-sm mb-2`}>
              {t("admin-health.models")}
            </div>
            <OutcomeTable rows={models} nameHead={t("admin-health.model")} />
          </div>
          <div>
            <div className={`font-medium text-sm mb-2`}>
              {t("admin-health.channels")}
            </div>
            <OutcomeTable
              rows={channels}
              nameHead={t("admin-health.channel")}
            />
          </div>
          <p className={`text-xs text-muted-foreground`}>
            {t("admin-health.note")}
          </p>
        </CardContent>
      </Card>
      <Card className={`admin-card`}>
        <CardHeader className={`select-none`}>
          <CardTitle>{t("admin-health.probe-title")}</CardTitle>
        </CardHeader>
        <CardContent>
          <ProbeCard />
        </CardContent>
      </Card>
    </div>
  );
}

export default Health;
