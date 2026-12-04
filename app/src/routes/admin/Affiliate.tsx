import { useState } from "react";
import { useTranslation } from "react-i18next";
import { PaginationAction } from "@/components/ui/pagination.tsx";
import { RotateCw } from "lucide-react";

import {
  AffiliateConfig,
  AgentProfile,
  getAffiliateConfig,
  getAgents,
  getWithdrawals,
  processWithdrawal,
  saveAgent,
  updateAffiliateConfig,
  Withdrawal,
  yuan,
} from "@/api/affiliate.ts";
import { withNotify } from "@/api/common.ts";
import { useEffectAsync } from "@/utils/hook.ts";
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
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table.tsx";
import ServerTime from "@/components/ServerTime.tsx";

function Row({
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

function Settings() {
  const { t } = useTranslation();
  const [conf, setConf] = useState<AffiliateConfig>({
    enabled: false,
    commission_rate: 0.1,
    withdraw_enabled: false,
    min_withdraw: 10,
    allow_existing_bind: false,
    plan_commission_rate: 0,
  });
  const [rate, setRate] = useState("10");
  const [planRate, setPlanRate] = useState("0");

  useEffectAsync(async () => {
    const res = await getAffiliateConfig();
    if (res.status && res.data) {
      setConf(res.data);
      setRate(String(Math.round(res.data.commission_rate * 1000) / 10));
      setPlanRate(
        String(Math.round((res.data.plan_commission_rate ?? 0) * 1000) / 10),
      );
    }
  }, []);

  const save = async () => {
    const res = await updateAffiliateConfig({
      ...conf,
      commission_rate: (parseFloat(rate) || 0) / 100,
      plan_commission_rate: (parseFloat(planRate) || 0) / 100,
    });
    withNotify(t, res, true);
  };

  const toggle = (key: keyof AffiliateConfig, label: string, tip: string) => (
    <div className={`flex flex-row items-center justify-between gap-4`}>
      <div className={`flex flex-col`}>
        <Label>{label}</Label>
        <p className={`text-xs text-muted-foreground`}>{tip}</p>
      </div>
      <Switch
        checked={conf[key] as boolean}
        onCheckedChange={(v) => setConf({ ...conf, [key]: v })}
      />
    </div>
  );

  return (
    <div className={`flex flex-col space-y-4`}>
      {toggle("enabled", t("admin-aff.enabled"), t("admin-aff.enabled-tip"))}
      <div className={`grid grid-cols-1 md:grid-cols-2 gap-4`}>
        <Row label={t("admin-aff.rate")} tip={t("admin-aff.rate-tip")}>
          <Input
            value={rate}
            inputMode={`decimal`}
            onChange={(e) => setRate(e.target.value)}
          />
        </Row>
        <Row
          label={t("admin-aff.plan-rate")}
          tip={t("admin-aff.plan-rate-tip")}
        >
          <Input
            value={planRate}
            inputMode={`decimal`}
            onChange={(e) => setPlanRate(e.target.value)}
          />
        </Row>
        <Row label={t("admin-aff.min-withdraw")}>
          <Input
            value={conf.min_withdraw}
            inputMode={`decimal`}
            onChange={(e) =>
              setConf({
                ...conf,
                min_withdraw: parseFloat(e.target.value) || 0,
              })
            }
          />
        </Row>
      </div>
      {toggle(
        "withdraw_enabled",
        t("admin-aff.withdraw"),
        t("admin-aff.withdraw-tip"),
      )}
      {toggle(
        "allow_existing_bind",
        t("admin-aff.existing-bind"),
        t("admin-aff.existing-bind-tip"),
      )}

      <div className={`flex flex-row`}>
        <Button className={`ml-auto`} loading={true} onClick={save}>
          {t("admin.system.save")}
        </Button>
      </div>
    </div>
  );
}

function Withdrawals() {
  const { t } = useTranslation();
  const [state, setState] = useState("pending");
  const [list, setList] = useState<Withdrawal[]>([]);
  const [notes, setNotes] = useState<Record<number, string>>({});
  // pages (19.71: only the newest 20 could be seen, older requests never)
  const [page, setPage] = useState(0);
  const [pages, setPages] = useState(0);

  const load = async (s = state, p = page) => {
    const res = await getWithdrawals(s, p);
    if (res.status) {
      setList(res.data ?? []);
      setPages(
        res.page_size > 0 ? Math.ceil((res.total || 0) / res.page_size) : 0,
      );
    } else withNotify(t, res);
  };

  useEffectAsync(async () => load(state, page), [state, page]);
  const switchState = (s: string) => {
    setPage(0);
    setState(s);
  };

  const act = async (w: Withdrawal, action: "paid" | "reject") => {
    const res = await processWithdrawal(w.id, action, notes[w.id] ?? "");
    withNotify(t, res, true);
    if (res.status) await load();
  };

  return (
    <div className={`flex flex-col space-y-3`}>
      <div className={`flex flex-row flex-wrap gap-2`}>
        {["pending", ""].map((s) => (
          <Button
            key={s}
            size={`sm`}
            variant={state === s ? `default` : `outline`}
            onClick={() => switchState(s)}
          >
            {s === "pending" ? t("admin-aff.pending") : t("admin-aff.all")}
          </Button>
        ))}
        <Button size={`icon-sm`} variant={`outline`} onClick={() => load()}>
          <RotateCw className={`h-4 w-4`} />
        </Button>
      </div>
      <p className={`text-xs text-muted-foreground`}>
        {t("admin-aff.withdraw-review-tip")}
      </p>
      <div className={`w-full overflow-x-auto`}>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className={`whitespace-nowrap`}>
                {t("admin-aff.time")}
              </TableHead>
              <TableHead className={`whitespace-nowrap`}>
                {t("admin-aff.user")}
              </TableHead>
              <TableHead className={`whitespace-nowrap`}>
                {t("admin-aff.amount")}
              </TableHead>
              <TableHead className={`whitespace-nowrap`}>
                {t("admin-aff.account")}
              </TableHead>
              <TableHead className={`whitespace-nowrap`}>
                {t("admin-aff.state")}
              </TableHead>
              <TableHead className={`whitespace-nowrap`}>
                {t("admin-aff.note")}
              </TableHead>
              <TableHead></TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {list.map((w) => (
              <TableRow key={w.id}>
                <TableCell className={`whitespace-nowrap`}>
                  <ServerTime value={w.created_at} />
                </TableCell>
                <TableCell className={`whitespace-nowrap`}>
                  {w.username}
                </TableCell>
                <TableCell className={`whitespace-nowrap`}>
                  ¥{yuan(w.amount)}
                </TableCell>
                <TableCell className={`min-w-[10rem]`}>{w.account}</TableCell>
                <TableCell className={`whitespace-nowrap`}>
                  {w.state === "paid" ? (
                    <Badge>{t("invite.state-paid")}</Badge>
                  ) : w.state === "rejected" ? (
                    <Badge variant={`outline`}>
                      {t("invite.state-rejected")}
                    </Badge>
                  ) : (
                    <Badge variant={`secondary`}>
                      {t("invite.state-pending")}
                    </Badge>
                  )}
                </TableCell>
                <TableCell className={`min-w-[8rem]`}>
                  {w.state === "pending" ? (
                    <Input
                      value={notes[w.id] ?? ""}
                      placeholder={t("admin-aff.note-placeholder")}
                      onChange={(e) =>
                        setNotes({ ...notes, [w.id]: e.target.value })
                      }
                    />
                  ) : (
                    w.note
                  )}
                </TableCell>
                <TableCell className={`whitespace-nowrap`}>
                  {w.state === "pending" && (
                    <div className={`flex flex-row gap-1`}>
                      <Button
                        size={`sm`}
                        loading={true}
                        onClick={() => act(w, "paid")}
                      >
                        {t("admin-aff.mark-paid")}
                      </Button>
                      <Button
                        size={`sm`}
                        variant={`outline`}
                        loading={true}
                        onClick={() => act(w, "reject")}
                      >
                        {t("admin-aff.reject")}
                      </Button>
                    </div>
                  )}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
        {list.length === 0 && (
          <p className={`text-sm text-muted-foreground text-center py-4`}>
            {t("admin-aff.empty")}
          </p>
        )}
        {pages > 1 && (
          <PaginationAction
            current={page}
            total={pages}
            onPageChange={setPage}
            offset
          />
        )}
      </div>
    </div>
  );
}

function Agents() {
  const { t } = useTranslation();
  const [list, setList] = useState<AgentProfile[]>([]);
  const [form, setForm] = useState({
    username: "",
    discount: "0.8",
    enabled: true,
    note: "",
  });

  const load = async () => {
    const res = await getAgents();
    if (res.status) setList(res.data ?? []);
  };
  useEffectAsync(load, []);

  const save = async () => {
    const res = await saveAgent(
      form.username.trim(),
      parseFloat(form.discount) || 0,
      form.enabled,
      form.note,
    );
    withNotify(t, res, true);
    if (res.status) {
      setForm({ username: "", discount: "0.8", enabled: true, note: "" });
      await load();
    }
  };

  return (
    <div className={`flex flex-col space-y-4`}>
      <div className={`grid grid-cols-1 md:grid-cols-4 gap-3 items-end`}>
        <Row label={t("admin-aff.username")}>
          <Input
            value={form.username}
            onChange={(e) => setForm({ ...form, username: e.target.value })}
          />
        </Row>
        <Row label={t("admin-aff.discount")}>
          <Input
            value={form.discount}
            inputMode={`decimal`}
            onChange={(e) => setForm({ ...form, discount: e.target.value })}
          />
        </Row>
        <Row label={t("admin-aff.note")}>
          <Input
            value={form.note}
            onChange={(e) => setForm({ ...form, note: e.target.value })}
          />
        </Row>
        <div className={`flex flex-row items-center gap-3 h-10`}>
          <Switch
            checked={form.enabled}
            onCheckedChange={(enabled) => setForm({ ...form, enabled })}
          />
          <Button
            className={`ml-auto`}
            loading={true}
            disabled={form.username.trim() === ""}
            onClick={save}
          >
            {t("admin-aff.save-agent")}
          </Button>
        </div>
      </div>
      <p className={`text-xs text-muted-foreground -mt-2`}>
        {t("admin-aff.discount-tip")}
      </p>
      <div className={`w-full overflow-x-auto`}>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className={`whitespace-nowrap`}>
                {t("admin-aff.username")}
              </TableHead>
              <TableHead className={`whitespace-nowrap`}>
                {t("admin-aff.discount")}
              </TableHead>
              <TableHead className={`whitespace-nowrap`}>
                {t("admin-aff.state")}
              </TableHead>
              <TableHead className={`whitespace-nowrap`}>
                {t("admin-aff.codes")}
              </TableHead>
              <TableHead className={`whitespace-nowrap`}>
                {t("admin-aff.spent")}
              </TableHead>
              <TableHead className={`whitespace-nowrap`}>
                {t("admin-aff.note")}
              </TableHead>
              <TableHead></TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {list.map((a) => (
              <TableRow key={a.user_id}>
                <TableCell className={`whitespace-nowrap`}>
                  {a.username}
                </TableCell>
                <TableCell>{a.discount}</TableCell>
                <TableCell className={`whitespace-nowrap`}>
                  {a.enabled ? (
                    <Badge>{t("admin-aff.on")}</Badge>
                  ) : (
                    <Badge variant={`outline`}>{t("admin-aff.off")}</Badge>
                  )}
                </TableCell>
                <TableCell className={`whitespace-nowrap`}>
                  {a.used_codes} / {a.codes}
                </TableCell>
                <TableCell>{a.spent}</TableCell>
                <TableCell>{a.note}</TableCell>
                <TableCell>
                  <Button
                    size={`sm`}
                    variant={`outline`}
                    onClick={() =>
                      setForm({
                        username: a.username,
                        discount: String(a.discount),
                        enabled: a.enabled,
                        note: a.note,
                      })
                    }
                  >
                    {t("admin-aff.edit")}
                  </Button>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
        {list.length === 0 && (
          <p className={`text-sm text-muted-foreground text-center py-4`}>
            {t("admin-aff.no-agents")}
          </p>
        )}
      </div>
    </div>
  );
}

function Affiliate() {
  const { t } = useTranslation();
  return (
    <div className={`system`}>
      <Card className={`admin-card system-card`}>
        <CardHeader className={`select-none`}>
          <CardTitle>{t("admin-aff.settings")}</CardTitle>
          <CardDescription>{t("admin-aff.settings-tip")}</CardDescription>
        </CardHeader>
        <CardContent>
          <Settings />
        </CardContent>
      </Card>
      <Card className={`admin-card system-card mt-4`}>
        <CardHeader className={`select-none`}>
          <CardTitle>{t("admin-aff.withdrawals")}</CardTitle>
        </CardHeader>
        <CardContent>
          <Withdrawals />
        </CardContent>
      </Card>
      <Card className={`admin-card system-card mt-4`}>
        <CardHeader className={`select-none`}>
          <CardTitle>{t("admin-aff.agents")}</CardTitle>
          <CardDescription>{t("admin-aff.agents-tip")}</CardDescription>
        </CardHeader>
        <CardContent>
          <Agents />
        </CardContent>
      </Card>
    </div>
  );
}

export default Affiliate;
