import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { useSelector } from "react-redux";
import { toast } from "sonner";
import { Copy, KeyRound, Pencil, Plus, RotateCw, Trash2 } from "lucide-react";

import {
  deleteApiKey,
  initialApiKey,
  KeysChangedEvent,
  listApiKey,
  updateApiKey,
  v1ApiKey,
} from "@/api/v1.ts";
import { withNotify } from "@/api/common.ts";
import { selectAuthenticated } from "@/store/auth.ts";
import { selectSupportModels } from "@/store/chat.ts";
import { useEffectAsync } from "@/utils/hook.ts";
import { copyClipboard } from "@/utils/dom.ts";
import { Button } from "@/components/ui/button.tsx";
import { Badge } from "@/components/ui/badge.tsx";
import { Input } from "@/components/ui/input.tsx";
import { NumberInput } from "@/components/ui/number-input.tsx";
import { Switch } from "@/components/ui/switch.tsx";
import { Textarea } from "@/components/ui/textarea.tsx";
import { Label } from "@/components/ui/label.tsx";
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
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog.tsx";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog.tsx";
import ServerTime from "@/components/ServerTime.tsx";

const NEVER = "1970-01-01 00:00:00";

// The key table can be wider than the card; the edit and delete buttons
// stay pinned to its right edge.
const stickyActions = `sticky right-0 z-[1] whitespace-nowrap bg-background shadow-[-8px_0_8px_-8px_rgba(0,0,0,0.35)]`;

type ExpiryOption =
  | "keep"
  | "never"
  | "hour"
  | "day"
  | "week"
  | "month"
  | "year";

const expiryDurations: Record<string, number> = {
  hour: 60 * 60 * 1000,
  day: 24 * 60 * 60 * 1000,
  week: 7 * 24 * 60 * 60 * 1000,
  month: 30 * 24 * 60 * 60 * 1000,
  year: 365 * 24 * 60 * 60 * 1000,
};

const expiryLabels: Record<ExpiryOption, string> = {
  keep: "key.expiredAt",
  never: "key.never",
  hour: "key.oneHour",
  day: "key.oneDay",
  week: "key.oneWeek",
  month: "key.oneMonth",
  year: "key.oneYear",
};

// toUTCString returns an RFC 3339 UTC time ("2026-11-16T05:00:00Z"). The
// server converts it to its own time zone, so the browser's time zone does
// not matter.
function toUTCString(date: Date): string {
  return date.toISOString().replace(/\.\d{3}Z$/, "Z");
}

function isNever(value?: string): boolean {
  return !value || value.startsWith("1970-01-01");
}

// isExpired uses the server's answer; expiry times are shown in the zone
// chosen in the settings (ServerTime, 19.84).
function isExpired(token: v1ApiKey): boolean {
  if (isNever(token.expired_at)) return false;
  return token.expired === true;
}

function getApiBase(): string {
  return `${window.location.origin}/v1`;
}

function splitModels(value: string): string[] {
  return value
    .split(/[,，\s]+/)
    .map((item) => item.trim())
    .filter((item) => item.length > 0);
}

type ModelPickerProps = {
  value: string;
  onChange: (value: string) => void;
};

// ModelPicker lets the user click the models a key may use. Nothing selected
// means every model is allowed. Models already in the whitelist but no longer
// offered by the site stay visible so they can be removed.
function ModelPicker({ value, onChange }: ModelPickerProps) {
  const { t } = useTranslation();
  const supportModels = useSelector(selectSupportModels);
  const selected = splitModels(value);

  const options = [
    ...supportModels.map((model) => ({ id: model.id, name: model.name })),
    ...selected
      .filter((id) => !supportModels.some((model) => model.id === id))
      .map((id) => ({ id, name: id })),
  ];

  const toggle = (id: string) => {
    const next = selected.includes(id)
      ? selected.filter((item) => item !== id)
      : [...selected, id];
    onChange(next.join(","));
  };

  return (
    <div className={`flex flex-col space-y-1.5`}>
      <div className={`flex flex-row items-center`}>
        <Label>{t("key.modelWhiteList")}</Label>
        <span className={`ml-2 text-xs text-muted-foreground`}>
          {selected.length > 0
            ? t("key.modelSelectedCount", { count: selected.length })
            : t("key.modelAllAllowed")}
        </span>
        <div className={`ml-auto flex flex-row space-x-1`}>
          <Button
            type={`button`}
            variant={`ghost`}
            size={`default-xs`}
            onClick={() => onChange(options.map((item) => item.id).join(","))}
          >
            {t("key.selectAll")}
          </Button>
          <Button
            type={`button`}
            variant={`ghost`}
            size={`default-xs`}
            onClick={() => onChange("")}
          >
            {t("key.clearAll")}
          </Button>
        </div>
      </div>
      <div
        className={`flex flex-row flex-wrap gap-1.5 max-h-48 overflow-y-auto rounded-md border p-2`}
      >
        {options.length === 0 ? (
          <span className={`text-xs text-muted-foreground`}>
            {t("key.modelAllAllowed")}
          </span>
        ) : (
          options.map((model) => {
            const active = selected.includes(model.id);
            return (
              <button
                key={model.id}
                type={`button`}
                title={model.id}
                aria-pressed={active}
                onClick={() => toggle(model.id)}
                className={
                  `rounded-full border px-2.5 py-1 text-xs font-mono transition-colors ` +
                  (active
                    ? `bg-primary text-primary-foreground border-primary`
                    : `bg-background hover:bg-accent`)
                }
              >
                {model.id}
              </button>
            );
          })
        )}
      </div>
      <p className={`text-xs text-muted-foreground`}>
        {t("key.modelWhiteListPickTip")}
      </p>
    </div>
  );
}

function TokenManager() {
  const { t } = useTranslation();
  const auth = useSelector(selectAuthenticated);

  const [tokens, setTokens] = useState<v1ApiKey[]>([]);
  const [loading, setLoading] = useState(false);

  const [form, setForm] = useState<v1ApiKey | null>(null);
  const [expiry, setExpiry] = useState<ExpiryOption>("never");
  const [saving, setSaving] = useState(false);
  const savingRef = useRef(false);

  const [createdKey, setCreatedKey] = useState("");
  const [deleting, setDeleting] = useState<v1ApiKey | null>(null);

  const refresh = async () => {
    if (!auth) return;
    setLoading(true);
    const resp = await listApiKey();
    setLoading(false);
    if (resp.status) setTokens(resp.data ?? []);
    else withNotify(t, resp);
  };

  useEffectAsync(refresh, [auth]);

  // a key made by the setup wizard's "generate key" button (19.110)
  const refreshRef = useRef(refresh);
  refreshRef.current = refresh;
  useEffect(() => {
    const reload = () => void refreshRef.current();
    window.addEventListener(KeysChangedEvent, reload);
    return () => window.removeEventListener(KeysChangedEvent, reload);
  }, []);

  const copy = async (value: string) => {
    await copyClipboard(value);
    toast.success(t("api.copied"), {
      description: t("api.copied-description"),
    });
  };

  const openCreate = () => {
    setForm({ ...initialApiKey, quota: 100 });
    setExpiry("never");
  };

  const openEdit = (token: v1ApiKey) => {
    setForm({ ...token });
    setExpiry(isNever(token.expired_at) ? "never" : "keep");
  };

  const save = async () => {
    // one save at a time (19.71: a double click made two keys)
    if (!form || savingRef.current) return;
    if (form.name.trim() === "") {
      toast.error(t("error"), { description: t("key.nameEmpty") });
      return;
    }

    let expiredAt = form.expired_at;
    if (expiry === "never") expiredAt = NEVER;
    else if (expiry !== "keep")
      expiredAt = toUTCString(new Date(Date.now() + expiryDurations[expiry]));

    savingRef.current = true;
    setSaving(true);
    const resp = await updateApiKey({ ...form, expired_at: expiredAt });
    savingRef.current = false;
    setSaving(false);

    if (!resp.status) {
      withNotify(t, resp);
      return;
    }

    const isNew = form.id <= 0;
    setForm(null);
    if (isNew && resp.data?.api_key) setCreatedKey(resp.data.api_key);
    else withNotify(t, resp, true);
    await refresh();
  };

  const confirmDelete = async () => {
    if (!deleting) return;
    const resp = await deleteApiKey(deleting.id);
    setDeleting(null);
    withNotify(t, resp, true);
    if (resp.status) await refresh();
  };

  if (!auth) return null;

  return (
    <div className={`flex flex-col space-y-4`}>
      <p className={`text-sm text-muted-foreground`}>{t("key.description")}</p>

      <div className={`flex flex-row items-center space-x-2`}>
        <Label className={`shrink-0`}>{t("key.apiBase")}</Label>
        <Input readOnly value={getApiBase()} className={`font-mono`} />
        <Button
          variant={`outline`}
          size={`icon`}
          className={`shrink-0`}
          onClick={() => copy(getApiBase())}
        >
          <Copy className={`h-4 w-4`} />
        </Button>
      </div>

      <div className={`flex flex-row items-center`}>
        <Button
          variant={`outline`}
          size={`icon-sm`}
          className={`mr-2`}
          onClick={refresh}
        >
          <RotateCw className={`h-4 w-4 ${loading ? "animate-spin" : ""}`} />
        </Button>
        <Button
          size={`default-sm`}
          classNameWrapper={`ml-auto`}
          className={`flex flex-row items-center`}
          onClick={openCreate}
        >
          <Plus className={`h-4 w-4 mr-1`} />
          {t("key.create")}
        </Button>
      </div>

      {tokens.length === 0 ? (
        <div
          className={`flex flex-col items-center justify-center py-6 text-sm text-muted-foreground`}
        >
          <KeyRound className={`h-6 w-6 mb-2`} />
          {t("key.noKeyWarningTip")}
        </div>
      ) : (
        <div className={`w-full overflow-x-auto`}>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className={`whitespace-nowrap`}>
                  {t("key.name")}
                </TableHead>
                <TableHead className={`whitespace-nowrap`}>
                  {t("key.key")}
                </TableHead>
                <TableHead className={`whitespace-nowrap`}>
                  {t("key.status")}
                </TableHead>
                <TableHead className={`whitespace-nowrap`}>
                  {t("key.usedQuota")}
                </TableHead>
                <TableHead className={`whitespace-nowrap`}>
                  {t("key.rateLimitShort")}
                </TableHead>
                <TableHead className={`whitespace-nowrap`}>
                  {t("key.expiredAt")}
                </TableHead>
                {/* the actions stay visible when the table scrolls sideways */}
                <TableHead className={stickyActions}></TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {tokens.map((token) => (
                <TableRow key={token.id}>
                  <TableCell className={`whitespace-nowrap`}>
                    {token.name}
                  </TableCell>
                  <TableCell className={`font-mono whitespace-nowrap`}>
                    {token.api_key}
                  </TableCell>
                  <TableCell className={`whitespace-nowrap`}>
                    {token.disabled ? (
                      <Badge variant={`outline`}>{t("key.disabled")}</Badge>
                    ) : isExpired(token) ? (
                      <Badge variant={`outline`}>{t("key.expired")}</Badge>
                    ) : (
                      <Badge>{t("key.active")}</Badge>
                    )}
                  </TableCell>
                  <TableCell className={`whitespace-nowrap`}>
                    {token.used_quota.toFixed(2)} /{" "}
                    {token.infinite_quota ? "∞" : token.quota.toFixed(2)}
                  </TableCell>
                  <TableCell className={`whitespace-nowrap`}>
                    {token.rate_limit && token.rate_limit > 0
                      ? t("key.rateLimitValue", { count: token.rate_limit })
                      : t("key.rateLimitNone")}
                  </TableCell>
                  <TableCell className={`whitespace-nowrap`}>
                    {isNever(token.expired_at) ? (
                      t("key.never")
                    ) : (
                      <ServerTime value={token.expired_at} />
                    )}
                  </TableCell>
                  <TableCell className={stickyActions}>
                    <div className={`flex flex-row space-x-1`}>
                      <Button
                        variant={`outline`}
                        size={`icon-sm`}
                        onClick={() => openEdit(token)}
                      >
                        <Pencil className={`h-4 w-4`} />
                      </Button>
                      <Button
                        variant={`light-destructive`}
                        size={`icon-sm`}
                        onClick={() => setDeleting(token)}
                      >
                        <Trash2 className={`h-4 w-4`} />
                      </Button>
                    </div>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}

      {/* Create / edit */}
      <Dialog
        open={form !== null}
        onOpenChange={(open) => !open && setForm(null)}
      >
        <DialogContent className={`max-h-[90vh] overflow-y-auto`}>
          <DialogHeader>
            <DialogTitle>
              {form && form.id > 0 ? t("key.update") : t("key.create")}
            </DialogTitle>
            <DialogDescription>{t("key.createTip")}</DialogDescription>
          </DialogHeader>
          {form && (
            <div className={`flex flex-col space-y-4 py-2`}>
              <div className={`flex flex-col space-y-1.5`}>
                <Label>{t("key.name")}</Label>
                <Input
                  value={form.name}
                  maxLength={64}
                  placeholder={t("key.namePlaceholder")}
                  onChange={(e) => setForm({ ...form, name: e.target.value })}
                />
              </div>

              <div className={`flex flex-row items-center justify-between`}>
                <Label>{t("key.infiniteQuota")}</Label>
                <Switch
                  checked={form.infinite_quota}
                  onCheckedChange={(value) =>
                    setForm({ ...form, infinite_quota: value })
                  }
                />
              </div>

              {!form.infinite_quota && (
                <div className={`flex flex-col space-y-1.5`}>
                  <Label>{t("key.quota")}</Label>
                  <NumberInput
                    value={form.quota}
                    min={0}
                    max={1000000000}
                    placeholder={t("key.quotaPlaceholder")}
                    onValueChange={(value) =>
                      setForm({ ...form, quota: value })
                    }
                  />
                  <p className={`text-xs text-muted-foreground`}>
                    {t("key.quotaTip")}
                  </p>
                </div>
              )}

              <div className={`flex flex-col space-y-1.5`}>
                <Label>{t("key.expiredAt")}</Label>
                <Select
                  value={expiry}
                  onValueChange={(value) => setExpiry(value as ExpiryOption)}
                >
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {(Object.keys(expiryLabels) as ExpiryOption[])
                      .filter(
                        (option) =>
                          option !== "keep" ||
                          (form.id > 0 && !isNever(form.expired_at)),
                      )
                      .map((option) => (
                        <SelectItem key={option} value={option}>
                          {option === "keep" ? (
                            <ServerTime value={form.expired_at} />
                          ) : (
                            t(expiryLabels[option])
                          )}
                        </SelectItem>
                      ))}
                  </SelectContent>
                </Select>
              </div>

              <div className={`flex flex-col space-y-1.5`}>
                <Label>{t("key.rateLimit")}</Label>
                <NumberInput
                  value={form.rate_limit ?? 0}
                  min={0}
                  max={100000}
                  acceptNegative={false}
                  onValueChange={(value) =>
                    setForm({ ...form, rate_limit: Math.floor(value) })
                  }
                />
                <p className={`text-xs text-muted-foreground`}>
                  {t("key.rateLimitTip")}
                </p>
              </div>

              <div className={`flex flex-col space-y-1.5`}>
                <Label>{t("key.memory")}</Label>
                <Select
                  value={(form.memory_mode ?? 0).toString()}
                  onValueChange={(value) =>
                    setForm({ ...form, memory_mode: parseInt(value) })
                  }
                >
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={`0`}>{t("key.memoryOff")}</SelectItem>
                    <SelectItem value={`1`}>
                      {t("key.memoryAccount")}
                    </SelectItem>
                    <SelectItem value={`2`}>{t("key.memoryOwn")}</SelectItem>
                  </SelectContent>
                </Select>
                <p className={`text-xs text-muted-foreground`}>
                  {t("key.memoryTip")}
                </p>
              </div>

              <div className={`flex flex-col space-y-1.5`}>
                <div className={`flex flex-row items-center justify-between`}>
                  <Label>{t("key.billingNote")}</Label>
                  <Switch
                    checked={!!form.billing_note}
                    onCheckedChange={(value) =>
                      setForm({ ...form, billing_note: value })
                    }
                  />
                </div>
                <p className={`text-xs text-muted-foreground`}>
                  {t("key.billingNoteTip")}
                </p>
              </div>

              <div className={`flex flex-col space-y-1.5`}>
                <div className={`flex flex-row items-center justify-between`}>
                  <Label>{t("key.knowledge")}</Label>
                  <Switch
                    checked={!!form.knowledge}
                    onCheckedChange={(value) =>
                      setForm({ ...form, knowledge: value })
                    }
                  />
                </div>
                <p className={`text-xs text-muted-foreground`}>
                  {t("key.knowledgeTip")}
                </p>
              </div>

              <ModelPicker
                value={form.model_whitelist}
                onChange={(value) =>
                  setForm({ ...form, model_whitelist: value })
                }
              />

              <div className={`flex flex-col space-y-1.5`}>
                <Label>{t("key.ipWhiteList")}</Label>
                <Textarea
                  value={form.ip_whitelist}
                  rows={2}
                  placeholder={t("key.ipWhiteListPlaceholder")}
                  onChange={(e) =>
                    setForm({ ...form, ip_whitelist: e.target.value })
                  }
                />
              </div>

              {form.id > 0 && (
                <div className={`flex flex-row items-center justify-between`}>
                  <Label>{t("key.disableToken")}</Label>
                  <Switch
                    checked={form.disabled}
                    onCheckedChange={(value) =>
                      setForm({ ...form, disabled: value })
                    }
                  />
                </div>
              )}
            </div>
          )}
          <DialogFooter>
            <Button variant={`outline`} onClick={() => setForm(null)}>
              {t("cancel")}
            </Button>
            <Button loading={saving} disabled={saving} onClick={save}>
              {t("save")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      {/* The full key is shown only once */}
      <Dialog
        open={createdKey !== ""}
        onOpenChange={(open) => !open && setCreatedKey("")}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t("key.createdTitle")}</DialogTitle>
            <DialogDescription>{t("key.createdDescription")}</DialogDescription>
          </DialogHeader>
          <div className={`flex flex-row items-center space-x-2 py-2`}>
            <Input readOnly value={createdKey} className={`font-mono`} />
            <Button
              variant={`outline`}
              size={`icon`}
              className={`shrink-0`}
              onClick={() => copy(createdKey)}
            >
              <Copy className={`h-4 w-4`} />
            </Button>
          </div>
          <DialogFooter>
            <Button onClick={() => setCreatedKey("")}>{t("close")}</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <AlertDialog
        open={deleting !== null}
        onOpenChange={(open) => !open && setDeleting(null)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("key.delete")}</AlertDialogTitle>
            <AlertDialogDescription>
              {t("key.deleteConfirm", { name: deleting?.name ?? "" })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("cancel")}</AlertDialogCancel>
            <AlertDialogAction onClick={confirmDelete}>
              {t("delete")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}

export default TokenManager;
