import React, { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { ChevronLeft, ChevronRight, Loader2, RotateCw } from "lucide-react";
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
import { Badge } from "@/components/ui/badge.tsx";
import { Input } from "@/components/ui/input.tsx";
import { Label } from "@/components/ui/label.tsx";
import { Switch } from "@/components/ui/switch.tsx";
import { Textarea } from "@/components/ui/textarea.tsx";
import { withNotify } from "@/api/common.ts";
import { banUserOperation } from "@/admin/api/chart.ts";
import {
  getRiskAlerts,
  getRiskConfig,
  markRiskSeen,
  RiskAlert,
  RiskAlertsResponse,
  RiskConfig,
  saveRiskConfig,
} from "@/admin/api/risk.ts";
import UserUsageDialog from "@/components/admin/UserUsageDialog.tsx";
import SecurityPolicy from "@/components/admin/SecurityPolicy.tsx";
import { cn } from "@/components/ui/lib/utils.ts";
import { mobile } from "@/utils/device.ts";
import ServerTime from "@/components/ServerTime.tsx";

// Risk control (19.57): what the site noticed (alerts, newest first) and
// the numbers that decide it.

const kindColors: Record<string, string> = {
  suspended: "bg-red-500/15 text-red-600 dark:text-red-400",
  key_ips: "bg-orange-500/15 text-orange-600 dark:text-orange-400",
  spend: "bg-amber-500/15 text-amber-700 dark:text-amber-400",
  pay_fail: "bg-sky-500/15 text-sky-700 dark:text-sky-400",
  refunds: "bg-violet-500/15 text-violet-700 dark:text-violet-400",
  upstream: "bg-rose-500/15 text-rose-700 dark:text-rose-400",
  upstream_quota: "bg-rose-500/15 text-rose-700 dark:text-rose-400",
  pay_down: "bg-red-500/15 text-red-600 dark:text-red-400",
  pay_notify: "bg-red-500/15 text-red-600 dark:text-red-400",
  disk: "bg-amber-500/15 text-amber-700 dark:text-amber-400",
};

function RiskAlerts() {
  const { t } = useTranslation();
  const [unseen, setUnseen] = useState(true);
  const [page, setPage] = useState(0);
  const [loading, setLoading] = useState(false);
  const [data, setData] = useState<RiskAlertsResponse | null>(null);
  const [viewing, setViewing] = useState<RiskAlert | null>(null);

  const load = async () => {
    setLoading(true);
    const resp = await getRiskAlerts(page, unseen);
    setData(resp);
    setLoading(false);
  };

  useEffect(() => {
    load();
  }, [page, unseen]);

  const seen = async (id: number) => {
    const resp = await markRiskSeen(id);
    withNotify(t, resp);
    if (resp.status) await load();
  };

  const ban = async (alert: RiskAlert) => {
    const resp = await banUserOperation(alert.user_id, !alert.banned);
    withNotify(t, resp, true);
    if (resp.status) await load();
  };

  // system alerts (19.61) are about the site, not an account
  const accountName = (alert: RiskAlert) =>
    alert.user_id === 0
      ? t("admin-risk.system")
      : alert.username || `#${alert.user_id}`;

  const actions = (alert: RiskAlert) => (
    <div className={`flex flex-row flex-wrap gap-1.5`}>
      {alert.user_id !== 0 && (
        <>
          <Button
            size={`sm`}
            variant={`outline`}
            onClick={() => setViewing(alert)}
          >
            {t("admin-risk.view")}
          </Button>
          <Button
            size={`sm`}
            variant={alert.banned ? `outline` : `destructive`}
            onClick={() => ban(alert)}
          >
            {alert.banned ? t("admin-risk.unban") : t("admin-risk.ban")}
          </Button>
        </>
      )}
      {!alert.seen && (
        <Button size={`sm`} variant={`ghost`} onClick={() => seen(alert.id)}>
          {t("admin-risk.seen")}
        </Button>
      )}
    </div>
  );

  const kindTag = (alert: RiskAlert) => (
    <span
      className={cn(
        "whitespace-nowrap rounded-md px-2 py-0.5 text-xs font-medium",
        kindColors[alert.kind] ?? "bg-muted",
      )}
    >
      {alert.kind_name}
    </span>
  );

  const list = data?.data ?? [];
  const pages = data ? Math.max(1, Math.ceil(data.total / data.page_size)) : 1;

  return (
    <div className={`flex flex-col space-y-3`}>
      <div className={`flex flex-row flex-wrap items-center gap-2`}>
        <Button
          size={`sm`}
          variant={unseen ? `default` : `outline`}
          onClick={() => {
            setPage(0);
            setUnseen(true);
          }}
        >
          {t("admin-risk.unseen")}
        </Button>
        <Button
          size={`sm`}
          variant={!unseen ? `default` : `outline`}
          onClick={() => {
            setPage(0);
            setUnseen(false);
          }}
        >
          {t("admin-risk.all")}
        </Button>
        <Button size={`icon-sm`} variant={`outline`} onClick={load}>
          {loading ? (
            <Loader2 className={`h-4 w-4 animate-spin`} />
          ) : (
            <RotateCw className={`h-4 w-4`} />
          )}
        </Button>
        {unseen && list.length > 0 && (
          <Button
            size={`sm`}
            variant={`outline`}
            className={`ml-auto`}
            onClick={() => seen(0)}
          >
            {t("admin-risk.seen-all")}
          </Button>
        )}
      </div>

      {data && !data.status && (
        <p className={`text-sm text-destructive`}>{data.error}</p>
      )}

      {list.length === 0 ? (
        <p className={`py-6 text-center text-sm text-muted-foreground`}>
          {unseen ? t("admin-risk.empty-unseen") : t("admin-risk.empty")}
        </p>
      ) : mobile ? (
        <div className={`flex flex-col gap-2`}>
          {list.map((alert) => (
            <div
              key={alert.id}
              className={cn(
                "flex flex-col gap-2 rounded-lg border p-3 text-sm",
                alert.seen && "opacity-60",
              )}
            >
              <div className={`flex flex-row flex-wrap items-center gap-2`}>
                {kindTag(alert)}
                <span className={`font-medium`}>{accountName(alert)}</span>
                {alert.banned && (
                  <Badge variant={`destructive`}>
                    {t("admin-risk.suspended")}
                  </Badge>
                )}
                <span className={`ml-auto text-xs text-muted-foreground`}>
                  <ServerTime value={alert.created_at} />
                </span>
              </div>
              <div>{alert.detail}</div>
              {actions(alert)}
            </div>
          ))}
        </div>
      ) : (
        <div className={`overflow-x-auto`}>
          <Table>
            <TableHeader>
              <TableRow className={`select-none whitespace-nowrap`}>
                <TableHead>{t("admin-risk.time")}</TableHead>
                <TableHead>{t("admin-risk.account")}</TableHead>
                <TableHead>{t("admin-risk.kind")}</TableHead>
                <TableHead>{t("admin-risk.detail")}</TableHead>
                <TableHead>{t("admin-risk.action")}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {list.map((alert) => (
                <TableRow
                  key={alert.id}
                  className={cn(alert.seen && "opacity-60")}
                >
                  <TableCell className={`whitespace-nowrap text-xs`}>
                    <ServerTime value={alert.created_at} />
                  </TableCell>
                  <TableCell className={`whitespace-nowrap`}>
                    <div className={`font-medium`}>{accountName(alert)}</div>
                    {alert.banned && (
                      <Badge variant={`destructive`} className={`mt-1`}>
                        {t("admin-risk.suspended")}
                      </Badge>
                    )}
                  </TableCell>
                  <TableCell>{kindTag(alert)}</TableCell>
                  <TableCell className={`min-w-[16rem] text-sm`}>
                    {alert.detail}
                  </TableCell>
                  <TableCell className={`min-w-[12rem]`}>
                    {actions(alert)}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}

      {pages > 1 && (
        <div className={`flex flex-row items-center justify-center gap-2`}>
          <Button
            size={`icon-sm`}
            variant={`outline`}
            disabled={page === 0}
            onClick={() => setPage(page - 1)}
          >
            <ChevronLeft className={`h-4 w-4`} />
          </Button>
          <span className={`text-sm text-muted-foreground`}>
            {page + 1} / {pages}
          </span>
          <Button
            size={`icon-sm`}
            variant={`outline`}
            disabled={page + 1 >= pages}
            onClick={() => setPage(page + 1)}
          >
            <ChevronRight className={`h-4 w-4`} />
          </Button>
        </div>
      )}

      {viewing && (
        <UserUsageDialog
          id={viewing.user_id}
          username={viewing.username}
          open={!!viewing}
          setOpen={(open) => !open && setViewing(null)}
        />
      )}
    </div>
  );
}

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

function RiskSettings() {
  const { t } = useTranslation();
  const [form, setForm] = useState<RiskConfig | null>(null);
  const [domains, setDomains] = useState("");
  const [words, setWords] = useState("");

  const load = async () => {
    const conf = await getRiskConfig();
    if (!conf) return;
    setForm(conf);
    setDomains((conf.blocked_email_domains ?? []).join("\n"));
    setWords((conf.jailbreak_words ?? []).join("\n"));
  };

  useEffect(() => {
    load();
  }, []);

  if (!form) return <Loader2 className={`h-4 w-4 animate-spin`} />;

  const num = (value: string) => {
    const n = parseFloat(value);
    return isNaN(n) ? 0 : n;
  };

  const save = async () => {
    const resp = await saveRiskConfig({
      ...form,
      register_gift_per_ip: Math.round(form.register_gift_per_ip),
      key_ip_alert: Math.round(form.key_ip_alert),
      suspend_blocks: Math.round(form.suspend_blocks),
      jailbreak_strikes: Math.round(form.jailbreak_strikes),
      key_request_alert: Math.round(form.key_request_alert),
      distill_alert: Math.round(form.distill_alert),
      template_alert: Math.round(form.template_alert),
      jailbreak_words: words
        .split(/\n+/)
        .map((w) => w.trim())
        .filter(Boolean),
      blocked_email_domains: domains
        .split(/[\s,，]+/)
        .map((d) => d.trim())
        .filter(Boolean),
    });
    withNotify(t, resp, true);
    if (resp.status) await load();
  };

  return (
    <div className={`flex flex-col space-y-5`}>
      <div className={`rounded-lg border bg-muted/40 p-3 text-sm leading-6`}>
        <div className={`font-medium`}>{t("admin-risk.fixed-title")}</div>
        <ul className={`mt-1 list-disc pl-5 text-muted-foreground`}>
          <li>{t("admin-risk.fixed-api")}</li>
          <li>{t("admin-risk.fixed-mail")}</li>
          <li>{t("admin-risk.fixed-moderation")}</li>
        </ul>
      </div>
      <div className={`grid grid-cols-1 gap-4 md:grid-cols-2`}>
        <Field
          label={t("admin-risk.gift-per-ip")}
          tip={t("admin-risk.gift-per-ip-tip")}
        >
          <Input
            type={`number`}
            min={1}
            value={form.register_gift_per_ip}
            onChange={(e) =>
              setForm({ ...form, register_gift_per_ip: num(e.target.value) })
            }
          />
        </Field>
        <Field
          label={t("admin-risk.suspend-blocks")}
          tip={t("admin-risk.suspend-blocks-tip")}
        >
          <Input
            type={`number`}
            min={1}
            value={form.suspend_blocks}
            onChange={(e) =>
              setForm({ ...form, suspend_blocks: num(e.target.value) })
            }
          />
        </Field>
        <Field
          label={t("admin-risk.spend-points")}
          tip={t("admin-risk.spend-points-tip")}
        >
          <Input
            type={`number`}
            min={1}
            value={form.spend_alert_points}
            onChange={(e) =>
              setForm({ ...form, spend_alert_points: num(e.target.value) })
            }
          />
        </Field>
        <Field
          label={t("admin-risk.distill-alert")}
          tip={t("admin-risk.distill-alert-tip")}
        >
          <Input
            type={`number`}
            min={1}
            value={form.distill_alert ?? 30}
            onChange={(e) =>
              setForm({ ...form, distill_alert: num(e.target.value) })
            }
          />
        </Field>
        <Field
          label={t("admin-risk.template-alert")}
          tip={t("admin-risk.template-alert-tip")}
        >
          <Input
            type={`number`}
            min={1}
            value={form.template_alert ?? 200}
            onChange={(e) =>
              setForm({ ...form, template_alert: num(e.target.value) })
            }
          />
        </Field>
        <Field
          label={t("admin-risk.key-requests")}
          tip={t("admin-risk.key-requests-tip")}
        >
          <Input
            type={`number`}
            min={1}
            value={form.key_request_alert ?? 500}
            onChange={(e) =>
              setForm({ ...form, key_request_alert: num(e.target.value) })
            }
          />
        </Field>
        <Field
          label={t("admin-risk.key-ips")}
          tip={t("admin-risk.key-ips-tip")}
        >
          <Input
            type={`number`}
            min={2}
            value={form.key_ip_alert}
            onChange={(e) =>
              setForm({ ...form, key_ip_alert: num(e.target.value) })
            }
          />
        </Field>
      </div>
      <div className={`flex flex-row items-center gap-3`}>
        <Switch
          checked={form.alert_mail}
          onCheckedChange={(alert_mail) => setForm({ ...form, alert_mail })}
        />
        <div className={`flex flex-col`}>
          <Label>{t("admin-risk.alert-mail")}</Label>
          <p className={`text-xs text-muted-foreground`}>
            {t("admin-risk.alert-mail-tip")}
          </p>
        </div>
      </div>
      {/* 19.97: anti-jailbreak on API requests */}
      <div className={`flex flex-row items-center gap-3`}>
        <Switch
          checked={form.jailbreak_check ?? true}
          onCheckedChange={(jailbreak_check) =>
            setForm({ ...form, jailbreak_check })
          }
        />
        <div className={`flex flex-col`}>
          <Label>{t("admin-risk.jailbreak-check")}</Label>
          <p className={`text-xs text-muted-foreground`}>
            {t("admin-risk.jailbreak-check-tip")}
          </p>
        </div>
      </div>
      <div className={`grid grid-cols-1 gap-4 md:grid-cols-2`}>
        <Field
          label={t("admin-risk.jailbreak-strikes")}
          tip={t("admin-risk.jailbreak-strikes-tip")}
        >
          <Input
            type={`number`}
            min={1}
            value={form.jailbreak_strikes ?? 3}
            onChange={(e) =>
              setForm({ ...form, jailbreak_strikes: num(e.target.value) })
            }
          />
        </Field>
        <Field
          label={t("admin-risk.jailbreak-words")}
          tip={t("admin-risk.jailbreak-words-tip")}
        >
          <Textarea
            rows={3}
            value={words}
            placeholder={`一行一个，例如：猫娘模式`}
            onChange={(e) => setWords(e.target.value)}
          />
        </Field>
      </div>
      <Field label={t("admin-risk.domains")} tip={t("admin-risk.domains-tip")}>
        <Textarea
          rows={3}
          value={domains}
          placeholder={`example-temp-mail.com`}
          onChange={(e) => setDomains(e.target.value)}
        />
      </Field>
      <div className={`flex flex-row`}>
        <Button className={`ml-auto`} onClick={save}>
          {t("save")}
        </Button>
      </div>
    </div>
  );
}

function Risk() {
  const { t } = useTranslation();
  return (
    <div className={cn("user-interface", mobile && "mobile")}>
      <Card className={`admin-card`}>
        <CardHeader className={`select-none`}>
          <CardTitle>{t("admin-risk.alerts-title")}</CardTitle>
          <CardDescription>{t("admin-risk.alerts-desc")}</CardDescription>
        </CardHeader>
        <CardContent>
          <RiskAlerts />
        </CardContent>
      </Card>
      <Card className={`admin-card`}>
        <CardHeader className={`select-none`}>
          <CardTitle>{t("admin-risk.settings-title")}</CardTitle>
          <CardDescription>{t("admin-risk.settings-desc")}</CardDescription>
        </CardHeader>
        <CardContent>
          <RiskSettings />
        </CardContent>
      </Card>
      <Card className={`admin-card`}>
        <CardHeader className={`select-none`}>
          <CardTitle>{t("admin-security.title")}</CardTitle>
          <CardDescription>{t("admin-security.desc")}</CardDescription>
        </CardHeader>
        <CardContent>
          <SecurityPolicy />
        </CardContent>
      </Card>
    </div>
  );
}

export default Risk;
