import { useEffect, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { Copy, Loader2, RotateCw } from "lucide-react";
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
import { getSourceReport, SourceReport } from "@/admin/api/source.ts";
import { useClipboard } from "@/utils/dom.ts";
import { cn } from "@/components/ui/lib/utils.ts";

// Registration sources (19.103): every promotion channel gets its own link
// (?from=tag); this page counts what each one brought.

// channels: the tags suggested for the usual places to promote.
const channels: { tag: string; name: string }[] = [
  { tag: "xhs", name: "小红书" },
  { tag: "zhihu", name: "知乎" },
  { tag: "juejin", name: "掘金" },
  { tag: "v2ex", name: "V2EX" },
  { tag: "bili", name: "B 站" },
  { tag: "douyin", name: "抖音" },
  { tag: "wechat", name: "微信" },
  { tag: "qq", name: "QQ 群" },
];

// sites: names for the sites that send visitors without a tag.
const sites: [string, string][] = [
  ["xiaohongshu.com", "小红书"],
  ["xhslink.com", "小红书"],
  ["zhihu.com", "知乎"],
  ["juejin.cn", "掘金"],
  ["v2ex.com", "V2EX"],
  ["bilibili.com", "B 站"],
  ["b23.tv", "B 站"],
  ["douyin.com", "抖音"],
  ["weixin.qq.com", "微信"],
  ["com.tencent.mm", "微信"],
  ["qq.com", "QQ"],
  ["baidu.com", "百度"],
  ["google.com", "Google"],
  ["bing.com", "必应"],
  ["github.com", "GitHub"],
  ["csdn.net", "CSDN"],
  ["weibo.com", "微博"],
];

function siteName(host: string): string {
  for (const [domain, name] of sites) {
    if (host === domain || host.endsWith("." + domain)) return name;
  }
  return host;
}

function day(d: Date): string {
  const p = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`;
}

type Preset = "7" | "30" | "month" | "last" | "all";

function presetRange(preset: Preset): [string, string] {
  const now = new Date();
  switch (preset) {
    case "7":
    case "30": {
      const from = new Date(now);
      from.setDate(from.getDate() - (Number(preset) - 1));
      return [day(from), day(now)];
    }
    case "month":
      return [day(new Date(now.getFullYear(), now.getMonth(), 1)), day(now)];
    case "last":
      return [
        day(new Date(now.getFullYear(), now.getMonth() - 1, 1)),
        day(new Date(now.getFullYear(), now.getMonth(), 0)),
      ];
    default:
      return ["", ""];
  }
}

function Sources() {
  const { t } = useTranslation();
  const copy = useClipboard();
  const [preset, setPreset] = useState<Preset>("30");
  const [range, setRange] = useState<[string, string]>(presetRange("30"));
  const [report, setReport] = useState<SourceReport | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [tag, setTag] = useState("xhs");

  const load = async (r: [string, string]) => {
    setLoading(true);
    const res = await getSourceReport(r[0], r[1]);
    setLoading(false);
    if (res.status && res.data) {
      setReport(res.data);
      setError("");
    } else {
      setError(res.error || "error");
    }
  };

  useEffect(() => {
    load(range);
  }, [range]);

  const label = (source: string): string => {
    if (source === "direct") return t("admin-source.direct");
    if (source === "invite") return t("admin-source.invite");
    if (source.startsWith("ref:"))
      return t("admin-source.from-site", { site: siteName(source.slice(4)) });
    const known = channels.find((c) => c.tag === source);
    return known ? `${known.name}（${source}）` : source;
  };

  const cleanTag = tag.trim();
  const link = useMemo(
    () =>
      `${window.location.origin}/?from=${encodeURIComponent(
        cleanTag || "xhs",
      )}`,
    [cleanTag],
  );

  const pick = (p: Preset) => {
    setPreset(p);
    setRange(presetRange(p));
  };

  return (
    <div className={`admin-source w-full h-full p-4 overflow-auto`}>
      <Card className={`admin-card mb-4`}>
        <CardHeader className={`select-none`}>
          <CardTitle>{t("admin-source.title")}</CardTitle>
          <CardDescription>{t("admin-source.description")}</CardDescription>
        </CardHeader>
        <CardContent className={`space-y-3`}>
          <div className={`text-sm font-medium`}>
            {t("admin-source.link-title")}
          </div>
          <div className={`flex flex-wrap gap-2`}>
            {channels.map((c) => (
              <Button
                key={c.tag}
                size={`sm`}
                variant={cleanTag === c.tag ? "default" : "outline"}
                onClick={() => setTag(c.tag)}
              >
                {c.name}
              </Button>
            ))}
          </div>
          <div className={`flex flex-col sm:flex-row gap-2 sm:items-center`}>
            <Input
              className={`sm:max-w-[200px]`}
              value={tag}
              maxLength={32}
              placeholder={t("admin-source.tag-placeholder")}
              onChange={(e) => setTag(e.target.value)}
            />
            <code
              className={`flex-1 min-w-0 break-all text-sm rounded-md border px-3 py-2`}
            >
              {link}
            </code>
            <Button variant={`outline`} onClick={() => copy(link)}>
              <Copy className={`h-4 w-4 mr-1.5`} />
              {t("admin-source.copy")}
            </Button>
          </div>
          <p className={`text-xs text-muted-foreground`}>
            {t("admin-source.link-tip")}
          </p>
        </CardContent>
      </Card>

      <Card className={`admin-card`}>
        <CardHeader className={`select-none`}>
          <CardTitle className={`flex items-center gap-2`}>
            {t("admin-source.report-title")}
            <Button
              size={`icon`}
              variant={`ghost`}
              className={`h-7 w-7`}
              onClick={() => load(range)}
            >
              {loading ? (
                <Loader2 className={`h-4 w-4 animate-spin`} />
              ) : (
                <RotateCw className={`h-4 w-4`} />
              )}
            </Button>
          </CardTitle>
          <CardDescription>
            {report?.since
              ? t("admin-source.since", { since: report.since })
              : t("admin-source.none-yet")}
          </CardDescription>
        </CardHeader>
        <CardContent className={`space-y-3`}>
          <div className={`flex flex-wrap gap-2 items-center`}>
            {(["7", "30", "month", "last", "all"] as Preset[]).map((p) => (
              <Button
                key={p}
                size={`sm`}
                variant={preset === p ? "default" : "outline"}
                onClick={() => pick(p)}
              >
                {t(`admin-source.preset-${p}`)}
              </Button>
            ))}
            <Input
              type={`date`}
              className={`w-[150px]`}
              value={range[0]}
              onChange={(e) => {
                setPreset("all");
                setRange([e.target.value, range[1]]);
              }}
            />
            <span className={`text-muted-foreground`}>~</span>
            <Input
              type={`date`}
              className={`w-[150px]`}
              value={range[1]}
              onChange={(e) => {
                setPreset("all");
                setRange([range[0], e.target.value]);
              }}
            />
          </div>
          {error && <p className={`text-sm text-destructive`}>{error}</p>}
          <div className={`w-full overflow-x-auto`}>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t("admin-source.col-source")}</TableHead>
                  <TableHead className={`text-right`}>
                    {t("admin-source.col-registered")}
                  </TableHead>
                  <TableHead className={`text-right`}>
                    {t("admin-source.col-active")}
                  </TableHead>
                  <TableHead className={`text-right`}>
                    {t("admin-source.col-paid")}
                  </TableHead>
                  <TableHead className={`text-right`}>
                    {t("admin-source.col-conversion")}
                  </TableHead>
                  <TableHead className={`text-right`}>
                    {t("admin-source.col-amount")}
                  </TableHead>
                  <TableHead className={`text-right`}>
                    {t("admin-source.col-used")}
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {(report?.rows ?? []).length === 0 && (
                  <TableRow>
                    <TableCell
                      colSpan={7}
                      className={`text-center text-muted-foreground`}
                    >
                      {t("admin-source.empty")}
                    </TableCell>
                  </TableRow>
                )}
                {(report?.rows ?? []).map((r) => (
                  <TableRow key={r.source}>
                    <TableCell className={`break-all`}>
                      {label(r.source)}
                    </TableCell>
                    <TableCell className={`text-right`}>
                      {r.registered}
                    </TableCell>
                    <TableCell className={`text-right`}>{r.active}</TableCell>
                    <TableCell className={`text-right`}>{r.paid}</TableCell>
                    <TableCell className={`text-right`}>
                      {r.conversion}%
                    </TableCell>
                    <TableCell className={`text-right`}>
                      ¥{r.amount.toFixed(2)}
                    </TableCell>
                    <TableCell className={`text-right`}>
                      {r.used.toFixed(2)}
                    </TableCell>
                  </TableRow>
                ))}
                {report && report.rows.length > 0 && (
                  <TableRow className={cn("font-medium")}>
                    <TableCell>{t("admin-source.total")}</TableCell>
                    <TableCell className={`text-right`}>
                      {report.total.registered}
                    </TableCell>
                    <TableCell className={`text-right`}>
                      {report.total.active}
                    </TableCell>
                    <TableCell className={`text-right`}>
                      {report.total.paid}
                    </TableCell>
                    <TableCell className={`text-right`}>
                      {report.total.conversion}%
                    </TableCell>
                    <TableCell className={`text-right`}>
                      ¥{report.total.amount.toFixed(2)}
                    </TableCell>
                    <TableCell className={`text-right`}>
                      {report.total.used.toFixed(2)}
                    </TableCell>
                  </TableRow>
                )}
              </TableBody>
            </Table>
          </div>
          <p className={`text-xs text-muted-foreground`}>
            {t("admin-source.notes")}
          </p>
        </CardContent>
      </Card>
    </div>
  );
}

export default Sources;
