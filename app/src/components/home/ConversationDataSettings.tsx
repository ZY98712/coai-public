import { useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select.tsx";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog.tsx";
import { Button } from "@/components/ui/button.tsx";
import { getRetention, saveRetention } from "@/api/retention.ts";
import { useEffectAsync } from "@/utils/hook.ts";
import { withNotify } from "@/api/common.ts";
import { useConversationActions } from "@/store/chat.ts";

// ConversationDataSettings (19.105): auto-delete of old conversations and
// deleting every conversation at once, on the account page.
const choices = [0, 7, 30, 90, 180, 365];

function ConversationDataSettings() {
  const { t } = useTranslation();
  const { removeAll } = useConversationActions();
  const [days, setDays] = useState<number | null>(null);
  const [since, setSince] = useState("");
  const [open, setOpen] = useState(false);

  useEffectAsync(async () => {
    const resp = await getRetention();
    if (resp.status) {
      setDays(resp.days ?? 0);
      setSince(resp.since ?? "");
    }
  }, []);

  const change = async (value: string) => {
    const next = Number(value);
    const before = days;
    setDays(next);
    const resp = await saveRetention(next);
    if (!resp.status) {
      setDays(before);
      withNotify(t, { status: false, error: resp.error ?? "" });
      return;
    }
    setSince(resp.since ?? "");
    toast.success(t("success"), {
      description:
        next === 0
          ? t("data-settings.auto-off")
          : t("data-settings.auto-on", { days: next }),
    });
  };

  const clearAll = async () => {
    const ok = await removeAll();
    setOpen(false);
    if (ok) toast.success(t("data-settings.cleared"));
    else toast.error(t("error"), { description: t("request-failed") });
  };

  return (
    <div className={`flex flex-col gap-4 px-1`}>
      {days !== null && (
        <div className={`flex flex-col gap-1.5`}>
          <div className={`flex flex-row flex-wrap items-center gap-3`}>
            <span className={`text-sm grow`}>{t("data-settings.auto")}</span>
            <Select value={String(days)} onValueChange={change}>
              <SelectTrigger className={`w-[140px]`}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {choices.map((d) => (
                  <SelectItem key={d} value={String(d)}>
                    {d === 0
                      ? t("data-settings.off")
                      : t("data-settings.days", { days: d })}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <span className={`text-xs text-muted-foreground`}>
            {t("data-settings.auto-desc")}
          </span>
          {days > 0 && since && (
            <span className={`text-xs text-muted-foreground`}>
              {t("data-settings.since", {
                since: since.slice(0, 10),
                days,
              })}
            </span>
          )}
        </div>
      )}
      <div className={`flex flex-row flex-wrap items-center gap-3`}>
        <div className={`flex flex-col gap-0.5 grow`}>
          <span className={`text-sm`}>{t("data-settings.clear")}</span>
          <span className={`text-xs text-muted-foreground`}>
            {t("data-settings.clear-desc")}
          </span>
        </div>
        <Button
          variant={`destructive`}
          size={`sm`}
          onClick={() => setOpen(true)}
        >
          {t("data-settings.clear-button")}
        </Button>
      </div>
      <p className={`text-xs text-muted-foreground`}>
        <a
          className={`underline underline-offset-4`}
          href={`/data.html`}
          target={`_blank`}
          rel={`noreferrer`}
        >
          {t("data-settings.data-page")}
        </a>
      </p>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent className={`max-w-[440px]`}>
          <DialogHeader>
            <DialogTitle>{t("data-settings.clear-title")}</DialogTitle>
            <DialogDescription>
              {t("data-settings.clear-warn")}
            </DialogDescription>
          </DialogHeader>
          <div className={`flex flex-row justify-end gap-2`}>
            <Button variant={`outline`} onClick={() => setOpen(false)}>
              {t("cancel")}
            </Button>
            <Button variant={`destructive`} loading={true} onClick={clearAll}>
              {t("data-settings.clear-confirm")}
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    </div>
  );
}

export default ConversationDataSettings;
