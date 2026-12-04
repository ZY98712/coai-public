import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useSelector } from "react-redux";
import {
  ChevronLeft,
  ChevronRight,
  Download,
  ReceiptText,
  RotateCw,
} from "lucide-react";

import {
  exportUsage,
  getUsageSummary,
  listUsage,
  UsageRecord,
  UsageSummary,
} from "@/api/usage.ts";
import { listApiKey, v1ApiKey } from "@/api/v1.ts";
import { withNotify } from "@/api/common.ts";
import { selectAuthenticated } from "@/store/auth.ts";
import { useEffectAsync } from "@/utils/hook.ts";
import { formatPoints, formatYuan, pointsToYuan } from "@/utils/money.ts";
import { Button } from "@/components/ui/button.tsx";
import { Badge } from "@/components/ui/badge.tsx";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select.tsx";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table.tsx";
import ServerTime from "@/components/ServerTime.tsx";
import { useClipboard } from "@/utils/dom.ts";

const PAGE_SIZE = 50;

type Translate = (key: string, options?: Record<string, unknown>) => string;

function formatTokens(value: number): string {
  return value.toLocaleString();
}

// Cost shows yuan first (what customers think in) and site points as a hint.
function Cost({ points }: { points: number }) {
  const { t } = useTranslation();
  return (
    <span title={t("usage.pointsTitle", { points: formatPoints(points) })}>
      {formatYuan(pointsToYuan(points))}
    </span>
  );
}

function keyLabel(
  t: Translate,
  tokenId: number,
  tokenName: string,
  agent?: string,
): string {
  // "API Key「name」" (19.87: a key named "测试" read like a test)
  if (tokenId > 0)
    return tokenName !== ""
      ? t("usage.subKey", { name: tokenName })
      : t("usage.deletedKey", { id: tokenId });
  if (agent === "api") return t("usage.mainKey");
  if (agent === undefined) return t("usage.webAndMainKey");
  return t("usage.web");
}

function SummaryTile({
  label,
  points,
  count,
}: {
  label: string;
  points: number;
  count?: number;
}) {
  const { t } = useTranslation();
  return (
    <div className={`flex flex-col rounded-md border px-3 py-2 min-w-0`}>
      <span className={`text-xs text-muted-foreground`}>{label}</span>
      <span className={`text-lg font-semibold`}>
        <Cost points={points} />
      </span>
      <span className={`text-xs text-muted-foreground`}>
        {formatPoints(points)} {t("usage.points")}
        {count !== undefined && ` · ${t("usage.requests", { count })}`}
      </span>
    </div>
  );
}

function UsageLog() {
  const { t } = useTranslation();
  const copy = useClipboard();
  const auth = useSelector(selectAuthenticated);

  const [summary, setSummary] = useState<UsageSummary | null>(null);
  const [records, setRecords] = useState<UsageRecord[]>([]);
  const [tokens, setTokens] = useState<v1ApiKey[]>([]);
  const [token, setToken] = useState("all");
  const [page, setPage] = useState(0);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(false);
  const [exporting, setExporting] = useState(false);

  const download = async (days: number) => {
    setExporting(true);
    const resp = await exportUsage(token, days);
    setExporting(false);
    if (!resp.status) withNotify(t, resp);
  };

  const load = async (nextToken: string, nextPage: number) => {
    if (!auth) return;
    setLoading(true);
    const [list, sum, keys] = await Promise.all([
      listUsage(nextToken, nextPage),
      getUsageSummary(),
      listApiKey(),
    ]);
    setLoading(false);

    if (list.status) {
      setRecords(list.data ?? []);
      setTotal(list.total ?? 0);
    } else withNotify(t, { status: false, error: list.error });
    if (sum.status && sum.data) setSummary(sum.data);
    if (keys.status) setTokens(keys.data ?? []);
  };

  useEffectAsync(async () => {
    await load(token, page);
  }, [auth, token, page]);

  if (!auth) return null;

  const pages = Math.max(1, Math.ceil(total / PAGE_SIZE));

  return (
    <div className={`flex flex-col space-y-4`}>
      <p className={`text-sm text-muted-foreground`}>
        {t("usage.description")}
      </p>

      {summary && (
        <div className={`grid grid-cols-1 sm:grid-cols-3 gap-2`}>
          <SummaryTile
            label={t("usage.today")}
            points={summary.today_quota}
            count={summary.today_count}
          />
          <SummaryTile label={t("usage.week")} points={summary.week_quota} />
          <SummaryTile
            label={t("usage.month")}
            points={summary.month_quota}
            count={summary.month_count}
          />
        </div>
      )}

      {summary && summary.keys.length > 0 && (
        <div className={`w-full overflow-x-auto`}>
          <p className={`text-sm font-medium mb-1`}>{t("usage.byKey")}</p>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className={`whitespace-nowrap`}>
                  {t("usage.key")}
                </TableHead>
                <TableHead className={`whitespace-nowrap`}>
                  {t("usage.count")}
                </TableHead>
                <TableHead className={`whitespace-nowrap`}>
                  {t("usage.todayCost")}
                </TableHead>
                <TableHead className={`whitespace-nowrap`}>
                  {t("usage.monthCost")}
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {summary.keys.map((key) => (
                <TableRow key={key.token_id}>
                  <TableCell className={`whitespace-nowrap`}>
                    {keyLabel(t, key.token_id, key.token_name)}
                  </TableCell>
                  <TableCell>{key.count}</TableCell>
                  <TableCell className={`whitespace-nowrap`}>
                    <Cost points={key.today_quota} />
                  </TableCell>
                  <TableCell className={`whitespace-nowrap`}>
                    <Cost points={key.quota} />
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}

      <div className={`flex flex-row items-center space-x-2`}>
        <Button
          variant={`outline`}
          size={`icon-sm`}
          className={`shrink-0`}
          onClick={() => load(token, page)}
        >
          <RotateCw className={`h-4 w-4 ${loading ? "animate-spin" : ""}`} />
        </Button>
        <Select
          value={token}
          onValueChange={(value) => {
            setToken(value);
            setPage(0);
          }}
        >
          <SelectTrigger className={`max-w-[16rem]`}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={`all`}>{t("usage.allKeys")}</SelectItem>
            <SelectItem value={`0`}>{t("usage.webAndMainKey")}</SelectItem>
            {tokens.map((item) => (
              <SelectItem key={item.id} value={item.id.toString()}>
                {item.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Select
          value={``}
          onValueChange={(value) => download(Number(value))}
          disabled={exporting}
        >
          <SelectTrigger
            className={`w-auto shrink-0 gap-1.5`}
            title={t("usage.export-tip")}
          >
            <Download className={`h-4 w-4`} />
            <span>{exporting ? t("usage.exporting") : t("usage.export")}</span>
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={`7`}>
              {t("usage.export-days", { days: 7 })}
            </SelectItem>
            <SelectItem value={`30`}>
              {t("usage.export-days", { days: 30 })}
            </SelectItem>
            <SelectItem value={`90`}>
              {t("usage.export-days", { days: 90 })}
            </SelectItem>
          </SelectContent>
        </Select>
      </div>

      <p className={`text-xs text-muted-foreground`}>
        {t("usage.verifyTip")}{" "}
        <a
          href={`/verify.html`}
          target={`_blank`}
          rel={`noreferrer`}
          className={`underline`}
        >
          {t("usage.verifyLink")}
        </a>
      </p>

      {records.length === 0 ? (
        <div
          className={`flex flex-col items-center justify-center py-6 text-sm text-muted-foreground`}
        >
          <ReceiptText className={`h-6 w-6 mb-2`} />
          {t("usage.empty")}
        </div>
      ) : (
        <div className={`w-full overflow-x-auto`}>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className={`whitespace-nowrap`}>
                  {t("usage.time")}
                </TableHead>
                <TableHead className={`whitespace-nowrap`}>
                  {t("usage.key")}
                </TableHead>
                <TableHead className={`whitespace-nowrap`}>
                  {t("usage.model")}
                </TableHead>
                <TableHead className={`whitespace-nowrap`}>
                  {t("usage.cost")}
                </TableHead>
                <TableHead className={`whitespace-nowrap`}>
                  {t("usage.input")}
                </TableHead>
                <TableHead className={`whitespace-nowrap`}>
                  {t("usage.output")}
                </TableHead>
                <TableHead className={`whitespace-nowrap`}>
                  {t("usage.cache")}
                </TableHead>
                <TableHead className={`whitespace-nowrap`}>
                  {t("usage.upstreamId")}
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {records.map((record) => (
                <TableRow key={record.id}>
                  <TableCell className={`whitespace-nowrap`}>
                    <ServerTime value={record.created_at} year={false} />
                  </TableCell>
                  <TableCell className={`whitespace-nowrap`}>
                    {keyLabel(
                      t,
                      record.token_id,
                      record.token_name,
                      record.agent,
                    )}
                  </TableCell>
                  <TableCell className={`whitespace-nowrap font-mono text-xs`}>
                    {record.model}
                    {record.upstream_model &&
                      record.upstream_model !== record.model && (
                        <div
                          className={`text-[11px] text-muted-foreground`}
                          title={t("usage.upstreamModelTip")}
                        >
                          {t("usage.upstreamModel", {
                            model: record.upstream_model,
                          })}
                        </div>
                      )}
                  </TableCell>
                  <TableCell className={`whitespace-nowrap`}>
                    {record.subscription ? (
                      <Badge variant={`outline`}>
                        {t("usage.subscription")}
                      </Badge>
                    ) : (
                      <Cost points={record.quota} />
                    )}
                    {record.usage_source !== "upstream" && (
                      <span
                        className={`ml-1 text-xs text-muted-foreground`}
                        title={t("usage.estimatedTip")}
                      >
                        {t("usage.estimated")}
                      </span>
                    )}
                  </TableCell>
                  <TableCell>{formatTokens(record.input_tokens)}</TableCell>
                  <TableCell>{formatTokens(record.output_tokens)}</TableCell>
                  <TableCell className={`whitespace-nowrap`}>
                    {record.cache_read_tokens > 0 ||
                    record.cache_write_tokens > 0
                      ? t("usage.cacheValue", {
                          read: formatTokens(record.cache_read_tokens),
                          write: formatTokens(record.cache_write_tokens),
                        })
                      : "-"}
                  </TableCell>
                  <TableCell className={`whitespace-nowrap font-mono text-xs`}>
                    {record.upstream_id ? (
                      <button
                        type={`button`}
                        className={`hover:underline`}
                        title={record.upstream_id}
                        onClick={() => copy(record.upstream_id ?? "")}
                      >
                        {record.upstream_id.length > 18
                          ? record.upstream_id.slice(0, 18) + "…"
                          : record.upstream_id}
                      </button>
                    ) : (
                      "-"
                    )}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}

      {total > PAGE_SIZE && (
        <div className={`flex flex-row items-center justify-end space-x-2`}>
          <span className={`text-xs text-muted-foreground`}>
            {t("usage.page", { page: page + 1, pages, total })}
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

      <p className={`text-xs text-muted-foreground`}>{t("usage.note")}</p>
    </div>
  );
}

export default UsageLog;
