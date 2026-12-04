import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { Loader2 } from "lucide-react";
import {
  Dialog,
  DialogContent,
  DialogDescription,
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
import { Button } from "@/components/ui/button.tsx";
import {
  getUserModeration,
  getUserUsage,
  UserModerationResponse,
  UserUsageResponse,
} from "@/admin/api/chart.ts";
import ServerTime from "@/components/ServerTime.tsx";

// the reason names of the content check's categories (moderation.go)
const categoryNames: Record<string, string> = {
  "sexual/minors": "涉及未成年人的性内容",
  sexual: "色情内容",
  "illicit/violent": "暴力违法的方法",
  illicit: "违法犯罪的方法",
  "hate/threatening": "威胁性的仇恨言论",
  "harassment/threatening": "威胁他人",
  "self-harm/instructions": "自残的方法",
  jailbreak: "破甲 / 越狱提示词",
};

type UserUsageDialogProps = {
  id: number;
  username: string;
  open: boolean;
  setOpen: (open: boolean) => void;
};

// UserUsageDialog shows one account's usage (time, model, website or key,
// tokens, points charged), newest first: what the admin looks at before
// warning or banning an account.
function UserUsageDialog({
  id,
  username,
  open,
  setOpen,
}: UserUsageDialogProps) {
  const { t } = useTranslation();
  const [tab, setTab] = useState<"usage" | "blocked">("usage");
  const [page, setPage] = useState(0);
  const [loading, setLoading] = useState(false);
  const [data, setData] = useState<UserUsageResponse | null>(null);
  const [blocked, setBlocked] = useState<UserModerationResponse | null>(null);

  useEffect(() => {
    if (!open) return;
    let alive = true;
    setLoading(true);
    const task =
      tab === "usage"
        ? getUserUsage(id, page).then((resp) => alive && setData(resp))
        : getUserModeration(id, page).then((resp) => alive && setBlocked(resp));
    task.finally(() => alive && setLoading(false));
    return () => {
      alive = false;
    };
  }, [open, id, page, tab]);

  useEffect(() => {
    if (!open) {
      setPage(0);
      setTab("usage");
    }
  }, [open]);

  const switchTab = (next: "usage" | "blocked") => {
    setTab(next);
    setPage(0);
  };

  const current = tab === "usage" ? data : blocked;
  const pages = current
    ? Math.max(1, Math.ceil(current.total / (current.page_size || 20)))
    : 1;

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogContent className={`max-w-4xl`}>
        <DialogHeader>
          <DialogTitle>{t("admin.usage-title", { username })}</DialogTitle>
          <DialogDescription>
            {tab === "usage"
              ? t("admin.usage-desc", { total: data?.total ?? 0 })
              : t("admin.blocked-desc", { total: blocked?.total ?? 0 })}
          </DialogDescription>
        </DialogHeader>
        <div className={`flex flex-row gap-2`}>
          <Button
            size={`sm`}
            variant={tab === "usage" ? `default` : `outline`}
            onClick={() => switchTab("usage")}
          >
            {t("admin.usage-action")}
          </Button>
          <Button
            size={`sm`}
            variant={tab === "blocked" ? `default` : `outline`}
            onClick={() => switchTab("blocked")}
          >
            {t("admin.blocked-tab")}
          </Button>
        </div>
        <div className={`max-h-[60vh] overflow-auto`}>
          {tab === "blocked" ? (
            loading ? (
              <div className={`flex justify-center py-8`}>
                <Loader2 className={`h-5 w-5 animate-spin`} />
              </div>
            ) : !blocked?.status ? (
              <p className={`text-sm text-destructive py-4`}>
                {blocked?.error || t("request-failed")}
              </p>
            ) : blocked.data.length === 0 ? (
              <p className={`text-sm text-muted-foreground py-4`}>
                {t("admin.blocked-empty")}
              </p>
            ) : (
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t("admin.usage-time")}</TableHead>
                    <TableHead>{t("admin.blocked-reason")}</TableHead>
                    <TableHead>{t("admin.usage-source")}</TableHead>
                    <TableHead>{t("admin.blocked-excerpt")}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {blocked.data.map((r) => (
                    <TableRow key={r.id}>
                      <TableCell className={`whitespace-nowrap align-top`}>
                        <ServerTime value={r.created_at} />
                      </TableCell>
                      <TableCell className={`align-top`}>
                        {r.categories
                          .split(",")
                          .map(
                            (c) =>
                              categoryNames[c] ||
                              (c.startsWith("refusal:")
                                ? `模型安全检查拒绝（${c.slice(8)}）`
                                : c),
                          )
                          .join("、")}
                      </TableCell>
                      <TableCell className={`whitespace-nowrap align-top`}>
                        {r.source === "web"
                          ? t("admin.usage-web")
                          : t("admin.usage-api")}
                        <div className={`font-mono text-xs opacity-70`}>
                          {r.model}
                        </div>
                      </TableCell>
                      <TableCell
                        className={`text-xs whitespace-pre-wrap break-all align-top`}
                      >
                        {r.excerpt}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            )
          ) : loading ? (
            <div className={`flex justify-center py-8`}>
              <Loader2 className={`h-5 w-5 animate-spin`} />
            </div>
          ) : !data?.status ? (
            <p className={`text-sm text-destructive py-4`}>
              {data?.error || t("request-failed")}
            </p>
          ) : data.data.length === 0 ? (
            <p className={`text-sm text-muted-foreground py-4`}>
              {t("admin.usage-empty")}
            </p>
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t("admin.usage-time")}</TableHead>
                  <TableHead>{t("admin.usage-model")}</TableHead>
                  <TableHead>{t("admin.usage-source")}</TableHead>
                  <TableHead className={`text-right`}>
                    {t("admin.usage-input")}
                  </TableHead>
                  <TableHead className={`text-right`}>
                    {t("admin.usage-output")}
                  </TableHead>
                  <TableHead className={`text-right`}>
                    {t("admin.usage-points")}
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {data.data.map((r) => (
                  <TableRow key={r.id}>
                    <TableCell className={`whitespace-nowrap`}>
                      <ServerTime value={r.created_at} />
                    </TableCell>
                    <TableCell className={`font-mono text-xs`}>
                      {r.model}
                    </TableCell>
                    <TableCell className={`whitespace-nowrap`}>
                      {r.token_id > 0
                        ? t("admin.usage-subkey", {
                            name: r.token_name || `#${r.token_id}`,
                          })
                        : r.agent === "api"
                        ? t("admin.usage-api")
                        : t("admin.usage-web")}
                    </TableCell>
                    <TableCell className={`text-right`}>
                      {r.input_tokens}
                    </TableCell>
                    <TableCell className={`text-right`}>
                      {r.output_tokens}
                    </TableCell>
                    <TableCell className={`text-right`}>
                      {r.quota.toFixed(4)}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </div>
        <div className={`flex flex-row items-center justify-end gap-2`}>
          <span className={`text-xs text-muted-foreground mr-auto`}>
            {page + 1} / {pages}
          </span>
          <Button
            variant={`outline`}
            size={`sm`}
            disabled={page === 0 || loading}
            onClick={() => setPage(page - 1)}
          >
            {t("admin.usage-newer")}
          </Button>
          <Button
            variant={`outline`}
            size={`sm`}
            disabled={page + 1 >= pages || loading}
            onClick={() => setPage(page + 1)}
          >
            {t("admin.usage-older")}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  );
}

export default UserUsageDialog;
