import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { Download, Loader2, RotateCw, Search } from "lucide-react";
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
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select.tsx";
import { Button } from "@/components/ui/button.tsx";
import { Input } from "@/components/ui/input.tsx";
import { Label } from "@/components/ui/label.tsx";
import { PaginationAction } from "@/components/ui/pagination.tsx";
import { toast } from "sonner";
import {
  AdminUsageFilter,
  AdminUsageRecord,
  AdminUsageResponse,
  exportAdminUsage,
  listAdminUsage,
} from "@/admin/api/usage.ts";
import { cn } from "@/components/ui/lib/utils.ts";
import { mobile } from "@/utils/device.ts";
import ServerTime from "@/components/ServerTime.tsx";

// Usage records (19.78): every account's requests in one list (the admin
// pages that used to sit here were ads for the upstream project's paid
// edition). Filter by account, model, source and dates; the totals are those
// of the whole filter; the export holds the same rows.

const emptyFilter: AdminUsageFilter = {
  user: "",
  model: "",
  source: "",
  from: "",
  to: "",
};

function points(v: number): string {
  return v.toLocaleString(undefined, { maximumFractionDigits: 4 });
}

function tokens(v: number): string {
  return v.toLocaleString();
}

function sourceLabel(t: (key: string) => string, r: AdminUsageRecord): string {
  // a sub-key shows as "API Key「name」" (19.87: a key named "测试" read
  // like a test request)
  if (r.token_id > 0)
    return r.token_name
      ? t("admin-record.sub-key").replace("{{name}}", r.token_name)
      : `${t("admin-record.deleted-key")} #${r.token_id}`;
  if (r.agent === "api") return t("admin-record.main-key");
  return t("admin-record.web");
}

function Tile({
  label,
  value,
  tip,
}: {
  label: string;
  value: string;
  tip?: string;
}) {
  return (
    <div className={`rounded-lg border bg-muted/30 p-3`}>
      <div className={`text-xs text-muted-foreground`}>{label}</div>
      <div className={`text-lg font-semibold mt-0.5`}>{value}</div>
      {tip && <div className={`text-xs text-muted-foreground`}>{tip}</div>}
    </div>
  );
}

function Record() {
  const { t } = useTranslation();
  const [draft, setDraft] = useState<AdminUsageFilter>(emptyFilter);
  const [filter, setFilter] = useState<AdminUsageFilter>(emptyFilter);
  const [page, setPage] = useState(0);
  const [data, setData] = useState<AdminUsageResponse | null>(null);
  const [models, setModels] = useState<string[]>([]);
  const [loading, setLoading] = useState(false);
  const [exporting, setExporting] = useState(false);

  const load = async () => {
    setLoading(true);
    const resp = await listAdminUsage(filter, page, models.length === 0);
    setLoading(false);
    if (!resp.status) {
      toast.error(t("admin-record.load-failed"), { description: resp.error });
    }
    if (resp.models) setModels(resp.models);
    setData(resp);
  };

  useEffect(() => {
    load();
  }, [filter, page]);

  const search = () => {
    setPage(0);
    setFilter({ ...draft, user: draft.user.trim() });
  };

  const reset = () => {
    setDraft(emptyFilter);
    setPage(0);
    setFilter(emptyFilter);
  };

  const byUser = (r: AdminUsageRecord) => {
    // "#12": only this account (a plain "12" also finds names with 12)
    const next = { ...draft, user: `#${r.user_id}` };
    setDraft(next);
    setPage(0);
    setFilter(next);
  };

  const doExport = async () => {
    if (exporting) return;
    setExporting(true);
    const resp = await exportAdminUsage(filter);
    setExporting(false);
    if (!resp.status) {
      toast.error(t("admin-record.export-failed"), { description: resp.error });
    }
  };

  const totals = data?.totals;
  const pages = data
    ? Math.max(1, Math.ceil(data.totals.count / (data.page_size || 50)))
    : 1;

  return (
    <div className={cn("user-interface", mobile && "mobile")}>
      <Card className={`admin-card`}>
        <CardHeader className={`select-none`}>
          <CardTitle>{t("admin-record.title")}</CardTitle>
          <CardDescription>{t("admin-record.desc")}</CardDescription>
        </CardHeader>
        <CardContent className={`flex flex-col space-y-4`}>
          <div
            className={`grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-5`}
          >
            <div className={`flex flex-col space-y-1.5`}>
              <Label>{t("admin-record.user")}</Label>
              <Input
                value={draft.user}
                placeholder={t("admin-record.user-placeholder")}
                onChange={(e) => setDraft({ ...draft, user: e.target.value })}
                onKeyDown={(e) => e.key === "Enter" && search()}
              />
            </div>
            <div className={`flex flex-col space-y-1.5`}>
              <Label>{t("admin-record.model")}</Label>
              <Select
                value={draft.model || "all"}
                onValueChange={(v) =>
                  setDraft({ ...draft, model: v === "all" ? "" : v })
                }
              >
                <SelectTrigger>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={`all`}>{t("admin-record.all")}</SelectItem>
                  {models.map((m) => (
                    <SelectItem key={m} value={m}>
                      {m}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div className={`flex flex-col space-y-1.5`}>
              <Label>{t("admin-record.source")}</Label>
              <Select
                value={draft.source || "all"}
                onValueChange={(v) =>
                  setDraft({
                    ...draft,
                    source: v === "all" ? "" : (v as "web" | "api"),
                  })
                }
              >
                <SelectTrigger>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={`all`}>{t("admin-record.all")}</SelectItem>
                  <SelectItem value={`web`}>{t("admin-record.web")}</SelectItem>
                  <SelectItem value={`api`}>{t("admin-record.api")}</SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div className={`flex flex-col space-y-1.5`}>
              <Label>{t("admin-record.from")}</Label>
              <Input
                type={`date`}
                value={draft.from}
                onChange={(e) => setDraft({ ...draft, from: e.target.value })}
              />
            </div>
            <div className={`flex flex-col space-y-1.5`}>
              <Label>{t("admin-record.to")}</Label>
              <Input
                type={`date`}
                value={draft.to}
                onChange={(e) => setDraft({ ...draft, to: e.target.value })}
              />
            </div>
          </div>
          <div className={`flex flex-row flex-wrap items-center gap-2`}>
            <Button onClick={search} disabled={loading}>
              <Search className={`h-4 w-4 mr-1.5`} />
              {t("admin-record.search")}
            </Button>
            <Button variant={`outline`} onClick={reset} disabled={loading}>
              {t("admin-record.reset")}
            </Button>
            <Button
              variant={`ghost`}
              size={`icon`}
              onClick={load}
              disabled={loading}
              aria-label={t("admin-record.refresh")}
            >
              <RotateCw className={cn("h-4 w-4", loading && "animate-spin")} />
            </Button>
            <Button
              variant={`outline`}
              className={`ml-auto`}
              onClick={doExport}
              disabled={exporting || !totals?.count}
            >
              {exporting ? (
                <Loader2 className={`h-4 w-4 mr-1.5 animate-spin`} />
              ) : (
                <Download className={`h-4 w-4 mr-1.5`} />
              )}
              {t("admin-record.export")}
            </Button>
          </div>

          {totals && (
            <div className={`grid grid-cols-2 gap-3 md:grid-cols-4`}>
              <Tile
                label={t("admin-record.total-requests")}
                value={tokens(totals.count)}
                tip={t("admin-record.total-users", { count: totals.users })}
              />
              <Tile
                label={t("admin-record.total-points")}
                value={points(totals.quota)}
                tip={`≈ ¥${(totals.quota / 10).toFixed(2)}`}
              />
              <Tile
                label={t("admin-record.total-input")}
                value={tokens(totals.input_tokens)}
              />
              <Tile
                label={t("admin-record.total-output")}
                value={tokens(totals.output_tokens)}
              />
            </div>
          )}

          {!data ? (
            <Loader2 className={`h-4 w-4 animate-spin`} />
          ) : data.data.length === 0 ? (
            <p className={`text-sm text-muted-foreground py-6 text-center`}>
              {t("admin-record.empty")}
            </p>
          ) : (
            <>
              <div className={`w-full overflow-x-auto`}>
                <Table className={`min-w-[760px]`}>
                  <TableHeader>
                    <TableRow>
                      <TableHead>{t("admin-record.col-time")}</TableHead>
                      <TableHead>{t("admin-record.col-user")}</TableHead>
                      <TableHead>{t("admin-record.col-source")}</TableHead>
                      <TableHead>{t("admin-record.col-model")}</TableHead>
                      <TableHead className={`text-right`}>
                        {t("admin-record.col-input")}
                      </TableHead>
                      <TableHead className={`text-right`}>
                        {t("admin-record.col-output")}
                      </TableHead>
                      <TableHead className={`text-right`}>
                        {t("admin-record.col-points")}
                      </TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {data.data.map((r) => (
                      <TableRow key={r.id}>
                        <TableCell className={`text-xs whitespace-nowrap`}>
                          <ServerTime value={r.created_at} />
                        </TableCell>
                        <TableCell>
                          <button
                            className={`text-left hover:underline`}
                            title={t("admin-record.only-this-user")}
                            onClick={() => byUser(r)}
                          >
                            {r.username || `#${r.user_id}`}
                          </button>
                          <span
                            className={`ml-1 text-xs text-muted-foreground`}
                          >
                            #{r.user_id}
                          </span>
                        </TableCell>
                        <TableCell className={`text-xs`}>
                          {sourceLabel(t, r)}
                        </TableCell>
                        <TableCell className={`text-xs break-all`}>
                          {r.model}
                          {r.subscription && (
                            <span className={`ml-1 text-muted-foreground`}>
                              ({t("admin-record.card")})
                            </span>
                          )}
                        </TableCell>
                        <TableCell className={`text-right text-xs`}>
                          {tokens(r.input_tokens)}
                        </TableCell>
                        <TableCell className={`text-right text-xs`}>
                          {tokens(r.output_tokens)}
                        </TableCell>
                        <TableCell className={`text-right font-medium`}>
                          {points(r.quota)}
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </div>
              <PaginationAction
                current={page}
                total={pages}
                onPageChange={setPage}
                offset
              />
            </>
          )}
          <p className={`text-xs text-muted-foreground`}>
            {t("admin-record.keep-tip")}
          </p>
        </CardContent>
      </Card>
    </div>
  );
}

export default Record;
