import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useDispatch } from "react-redux";
import { toast } from "sonner";
import { Copy, HandCoins } from "lucide-react";

import {
  AffiliateInfo,
  bindInviteCode,
  Commission,
  convertRebate,
  getAffiliateInfo,
  getCommissions,
  getMyWithdrawals,
  inviteLink,
  money,
  requestWithdraw,
  Withdrawal,
  yuan,
} from "@/api/affiliate.ts";
import { withNotify } from "@/api/common.ts";
import { refreshQuota } from "@/store/quota.ts";
import { AppDispatch } from "@/store";
import { useEffectAsync } from "@/utils/hook.ts";
import { copyClipboard } from "@/utils/dom.ts";
import { Button } from "@/components/ui/button.tsx";
import { Input } from "@/components/ui/input.tsx";
import { Label } from "@/components/ui/label.tsx";
import { Badge } from "@/components/ui/badge.tsx";
import { PaginationAction } from "@/components/ui/pagination.tsx";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog.tsx";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table.tsx";
import ServerTime from "@/components/ServerTime.tsx";

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div className={`flex flex-col rounded-md border px-3 py-2 min-w-0`}>
      <span className={`text-xs text-muted-foreground`}>{label}</span>
      <span className={`text-lg font-semibold`}>{value}</span>
    </div>
  );
}

function InviteBox() {
  const { t } = useTranslation();
  const dispatch: AppDispatch = useDispatch();
  const [info, setInfo] = useState<AffiliateInfo | null>(null);
  const [tab, setTab] = useState<"commission" | "withdrawal">("commission");
  const [commissions, setCommissions] = useState<Commission[]>([]);
  const [withdrawals, setWithdrawals] = useState<Withdrawal[]>([]);
  // pages of the two lists (19.71: only the newest 20 could be seen)
  const [cPage, setCPage] = useState(0);
  const [wPage, setWPage] = useState(0);
  const [cPages, setCPages] = useState(0);
  const [wPages, setWPages] = useState(0);
  const [dialog, setDialog] = useState<"" | "convert" | "withdraw">("");
  const [amount, setAmount] = useState("");
  const [account, setAccount] = useState("");
  const [bindCode, setBindCode] = useState("");

  const load = async () => {
    const res = await getAffiliateInfo();
    if (!res.status || !res.data) return;
    setInfo(res.data);
    if (!res.data.enabled) return;
    const [c, w] = await Promise.all([
      getCommissions(cPage),
      getMyWithdrawals(wPage),
    ]);
    if (c.status) {
      setCommissions(c.data ?? []);
      setCPages(pageCount(c.total, c.page_size));
    }
    if (w.status) {
      setWithdrawals(w.data ?? []);
      setWPages(pageCount(w.total, w.page_size));
    }
  };

  useEffectAsync(load, [cPage, wPage]);

  if (!info || !info.enabled) return null;

  // rebates of the last 7 days cannot be used yet (a top-up can still be
  // refunded in that time)
  const usable = Math.max(0, info.balance - (info.maturing ?? 0));
  const link = inviteLink(info.invite_code);
  const copy = async () => {
    await copyClipboard(link);
    toast.success(t("invite.copied"));
  };

  const submit = async () => {
    const res =
      dialog === "convert"
        ? await convertRebate(amount.trim())
        : await requestWithdraw(amount.trim(), account.trim());
    withNotify(t, res, true);
    if (!res.status) return;
    setDialog("");
    setAmount("");
    setAccount("");
    if (dialog === "convert") dispatch(refreshQuota());
    await load();
  };

  const bind = async () => {
    const res = await bindInviteCode(bindCode.trim());
    withNotify(t, res, true);
    if (res.status) await load();
  };

  const stateBadge = (state: string) =>
    state === "paid" ? (
      <Badge>{t("invite.state-paid")}</Badge>
    ) : state === "rejected" ? (
      <Badge variant={`outline`}>{t("invite.state-rejected")}</Badge>
    ) : (
      <Badge variant={`secondary`}>{t("invite.state-pending")}</Badge>
    );

  return (
    <div
      className={`w-full border rounded-lg p-4 bg-background flex flex-col space-y-4 mb-4`}
    >
      <div className={`flex flex-row items-center`}>
        <HandCoins className={`h-5 w-5 mr-2`} />
        <h3 className={`font-medium`}>{t("invite.title")}</h3>
      </div>
      <p className={`text-sm text-muted-foreground`}>
        {t("invite.description", {
          rate: Math.round(info.commission_rate * 1000) / 10,
        })}
        {(() => {
          const r = Math.round(info.commission_rate * 1000) / 10;
          const p = Math.round((info.plan_commission_rate ?? 0) * 1000) / 10;
          if (p === r) return null;
          return ` ${
            p > 0
              ? t("invite.plan-commission", { rate: p })
              : t("invite.no-plan-commission")
          }`;
        })()}
      </p>

      <div className={`flex flex-row items-center space-x-2`}>
        <Input readOnly value={link} className={`font-mono text-xs`} />
        <Button
          variant={`outline`}
          size={`icon`}
          className={`shrink-0`}
          onClick={copy}
        >
          <Copy className={`h-4 w-4`} />
        </Button>
      </div>

      <div className={`grid grid-cols-2 md:grid-cols-4 gap-2`}>
        <Stat label={t("invite.referrals")} value={String(info.referrals)} />
        <Stat label={t("invite.total")} value={money(info.total)} />
        <Stat label={t("invite.balance")} value={money(info.balance)} />
        <Stat label={t("invite.pending")} value={money(info.pending)} />
      </div>

      {(info.maturing ?? 0) > 0 && (
        <p className={`text-xs text-muted-foreground -mt-2`}>
          {t("invite.maturing-tip", { amount: money(info.maturing ?? 0) })}
        </p>
      )}

      <div className={`flex flex-row flex-wrap gap-2`}>
        <Button
          disabled={usable <= 0}
          onClick={() => {
            setAmount(yuan(usable));
            setDialog("convert");
          }}
        >
          {t("invite.convert")}
        </Button>
        {info.withdraw_enabled && (
          <Button
            variant={`outline`}
            disabled={usable < info.min_withdraw}
            onClick={() => {
              setAmount(yuan(usable));
              setDialog("withdraw");
            }}
          >
            {t("invite.withdraw")}
          </Button>
        )}
      </div>
      {info.withdraw_enabled && (
        <p className={`text-xs text-muted-foreground -mt-2`}>
          {t("invite.withdraw-tip", { min: yuan(info.min_withdraw) })}
        </p>
      )}

      {info.allow_existing_bind && !info.bound && (
        <div className={`flex flex-row items-center space-x-2`}>
          <Input
            value={bindCode}
            placeholder={t("invite.bind-placeholder")}
            onChange={(e) => setBindCode(e.target.value)}
          />
          <Button
            variant={`outline`}
            className={`shrink-0 whitespace-nowrap`}
            disabled={bindCode.trim() === ""}
            onClick={bind}
          >
            {t("invite.bind")}
          </Button>
        </div>
      )}

      <div className={`flex flex-row space-x-2`}>
        <Button
          size={`sm`}
          variant={tab === "commission" ? `default` : `outline`}
          onClick={() => setTab("commission")}
        >
          {t("invite.records")}
        </Button>
        <Button
          size={`sm`}
          variant={tab === "withdrawal" ? `default` : `outline`}
          onClick={() => setTab("withdrawal")}
        >
          {t("invite.withdrawals")}
        </Button>
      </div>

      <div className={`w-full overflow-x-auto`}>
        {tab === "commission" ? (
          commissions.length === 0 ? (
            <p className={`text-sm text-muted-foreground text-center py-4`}>
              {t("invite.no-records")}
            </p>
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead className={`whitespace-nowrap`}>
                    {t("invite.time")}
                  </TableHead>
                  <TableHead className={`whitespace-nowrap`}>
                    {t("invite.invitee")}
                  </TableHead>
                  <TableHead className={`whitespace-nowrap`}>
                    {t("invite.paid")}
                  </TableHead>
                  <TableHead className={`whitespace-nowrap`}>
                    {t("invite.rebate")}
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {commissions.map((c, i) => (
                  <TableRow key={i}>
                    <TableCell className={`whitespace-nowrap`}>
                      <ServerTime value={c.created_at} />
                    </TableCell>
                    <TableCell>{c.invitee}</TableCell>
                    <TableCell>{money(c.paid)}</TableCell>
                    <TableCell>{money(c.commission)}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )
        ) : null}
        {tab === "commission" && cPages > 1 && (
          <PaginationAction
            current={cPage}
            total={cPages}
            onPageChange={setCPage}
            offset
          />
        )}
        {tab === "commission" ? null : withdrawals.length === 0 ? (
          <p className={`text-sm text-muted-foreground text-center py-4`}>
            {t("invite.no-records")}
          </p>
        ) : (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className={`whitespace-nowrap`}>
                  {t("invite.time")}
                </TableHead>
                <TableHead className={`whitespace-nowrap`}>
                  {t("invite.amount")}
                </TableHead>
                <TableHead className={`whitespace-nowrap`}>
                  {t("invite.status")}
                </TableHead>
                <TableHead className={`whitespace-nowrap`}>
                  {t("invite.note")}
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {withdrawals.map((w) => (
                <TableRow key={w.id}>
                  <TableCell className={`whitespace-nowrap`}>
                    <ServerTime value={w.created_at} />
                  </TableCell>
                  <TableCell>¥{yuan(w.amount)}</TableCell>
                  <TableCell className={`whitespace-nowrap`}>
                    {stateBadge(w.state)}
                  </TableCell>
                  <TableCell>{w.note}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
        {tab === "withdrawal" && wPages > 1 && (
          <PaginationAction
            current={wPage}
            total={wPages}
            onPageChange={setWPage}
            offset
          />
        )}
      </div>

      <Dialog open={dialog !== ""} onOpenChange={(o) => !o && setDialog("")}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>
              {dialog === "convert"
                ? t("invite.convert")
                : t("invite.withdraw")}
            </DialogTitle>
            <DialogDescription>
              {dialog === "convert"
                ? t("invite.convert-tip")
                : t("invite.withdraw-dialog-tip")}
            </DialogDescription>
          </DialogHeader>
          <div className={`flex flex-col space-y-3`}>
            <div className={`flex flex-col space-y-1.5`}>
              <Label>{t("invite.amount")}</Label>
              <Input
                value={amount}
                inputMode={`decimal`}
                onChange={(e) => setAmount(e.target.value)}
              />
            </div>
            {dialog === "withdraw" && (
              <div className={`flex flex-col space-y-1.5`}>
                <Label>{t("invite.account")}</Label>
                <Input
                  value={account}
                  placeholder={t("invite.account-placeholder")}
                  onChange={(e) => setAccount(e.target.value)}
                />
              </div>
            )}
          </div>
          <DialogFooter>
            <Button variant={`outline`} onClick={() => setDialog("")}>
              {t("cancel")}
            </Button>
            <Button loading={true} onClick={submit}>
              {t("confirm")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}

export default InviteBox;

function pageCount(total: number, size: number) {
  return size > 0 ? Math.ceil((total || 0) / size) : 0;
}
