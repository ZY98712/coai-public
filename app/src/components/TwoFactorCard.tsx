import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { QRCodeSVG } from "qrcode.react";
import { toast } from "sonner";
import { Copy, ShieldCheck } from "lucide-react";
import { Button } from "@/components/ui/button.tsx";
import { Input } from "@/components/ui/input.tsx";
import { Label } from "@/components/ui/label.tsx";
import {
  disableTwoFactor,
  enableTwoFactor,
  getTwoFactorStatus,
  setupTwoFactor,
  TwoFactorStatus,
} from "@/api/twofa.ts";
import { copyClipboard } from "@/utils/dom.ts";
import { useDispatch } from "react-redux";
import { validateToken } from "@/store/auth.ts";

// TwoFactorCard: turn two-step verification on (QR code, first code, backup
// codes shown once) or off (password and a code; not for admins). Used in
// the account page and, for admins who have not turned it on, in front of
// the admin panel (19.61).
function TwoFactorCard({ onEnabled }: { onEnabled?: () => void }) {
  const { t } = useTranslation();
  const dispatch = useDispatch();
  const [state, setState] = useState<TwoFactorStatus | null>(null);
  const [setup, setSetup] = useState<{ secret: string; uri: string } | null>(
    null,
  );
  const [code, setCode] = useState("");
  const [codes, setCodes] = useState<string[] | null>(null);
  const [disabling, setDisabling] = useState(false);
  const [password, setPassword] = useState("");

  const load = async () => setState(await getTwoFactorStatus());
  useEffect(() => {
    load();
  }, []);

  if (!state) return null;

  const start = async () => {
    const resp = await setupTwoFactor();
    if (!resp.status || !resp.secret || !resp.uri) {
      toast.error(t("error"), { description: resp.error });
      return;
    }
    setSetup({ secret: resp.secret, uri: resp.uri });
    setCode("");
  };

  const enable = async () => {
    const resp = await enableTwoFactor(code.trim());
    if (!resp.status) {
      toast.error(t("error"), { description: resp.error });
      return;
    }
    // logins made before no longer work (19.71): this page keeps going with
    // the new token
    if (resp.token) validateToken(dispatch, resp.token);
    setCodes(resp.backup_codes ?? []);
    setSetup(null);
    toast.success(t("twofa.enabled-toast"));
    await load();
  };

  const disable = async () => {
    const resp = await disableTwoFactor(password, code.trim());
    if (!resp.status) {
      toast.error(t("error"), { description: resp.error });
      return;
    }
    setDisabling(false);
    setPassword("");
    setCode("");
    toast.success(t("twofa.disabled-toast"));
    await load();
  };

  if (codes) {
    return (
      <div className={`flex flex-col gap-3 text-sm`}>
        <p className={`font-medium text-foreground`}>
          {t("twofa.codes-title")}
        </p>
        <p className={`text-muted-foreground`}>{t("twofa.codes-desc")}</p>
        <div
          className={`grid grid-cols-2 gap-1.5 rounded-md border bg-muted/40 p-3 font-mono text-sm`}
        >
          {codes.map((c) => (
            <span key={c}>{c}</span>
          ))}
        </div>
        <div className={`flex flex-row flex-wrap gap-2`}>
          <Button
            variant={`outline`}
            size={`sm`}
            onClick={async () => {
              await copyClipboard(codes.join("\n"));
              toast.success(t("twofa.copied"));
            }}
          >
            <Copy className={`mr-1.5 h-3.5 w-3.5`} />
            {t("twofa.copy-codes")}
          </Button>
          <Button
            size={`sm`}
            onClick={() => {
              setCodes(null);
              onEnabled?.();
            }}
          >
            {t("twofa.codes-saved")}
          </Button>
        </div>
      </div>
    );
  }

  if (state.enabled) {
    return (
      <div className={`flex flex-col gap-3 text-sm`}>
        <p className={`flex flex-row items-center gap-2 font-medium`}>
          <ShieldCheck className={`h-4 w-4 text-green-600`} />
          {t("twofa.on", { count: state.backups_left })}
        </p>
        {state.required ? (
          <p className={`text-xs text-muted-foreground`}>
            {t("twofa.admin-keep")}
          </p>
        ) : disabling ? (
          <div className={`flex flex-col gap-2`}>
            <Label>{t("twofa.password")}</Label>
            <Input
              type={`password`}
              value={password}
              onChange={(e) => setPassword(e.target.value)}
            />
            <Label>{t("twofa.code")}</Label>
            <Input
              value={code}
              inputMode={`numeric`}
              onChange={(e) => setCode(e.target.value)}
            />
            <div className={`flex flex-row gap-2`}>
              <Button
                variant={`outline`}
                size={`sm`}
                onClick={() => setDisabling(false)}
              >
                {t("cancel")}
              </Button>
              <Button
                variant={`destructive`}
                size={`sm`}
                disabled={!password || !code.trim()}
                onClick={disable}
              >
                {t("twofa.disable")}
              </Button>
            </div>
          </div>
        ) : (
          <div>
            <Button
              variant={`outline`}
              size={`sm`}
              onClick={() => setDisabling(true)}
            >
              {t("twofa.disable")}
            </Button>
          </div>
        )}
      </div>
    );
  }

  if (!setup) {
    return (
      <div className={`flex flex-col gap-3 text-sm`}>
        <p className={`text-muted-foreground`}>
          {state.required ? t("twofa.admin-required") : t("twofa.off")}
        </p>
        <div>
          <Button size={`sm`} onClick={start}>
            {t("twofa.start")}
          </Button>
        </div>
      </div>
    );
  }

  return (
    <div className={`flex flex-col gap-3 text-sm`}>
      <p>{t("twofa.step1")}</p>
      <div className={`flex flex-col items-start gap-3 sm:flex-row`}>
        <div className={`rounded-md bg-white p-2`}>
          <QRCodeSVG value={setup.uri} size={168} />
        </div>
        <div
          className={`flex min-w-0 flex-col gap-1 text-xs text-muted-foreground`}
        >
          <span>{t("twofa.manual")}</span>
          <code
            className={`break-all rounded bg-muted px-2 py-1 text-foreground`}
          >
            {setup.secret}
          </code>
        </div>
      </div>
      <p>{t("twofa.step2")}</p>
      <div className={`flex flex-row gap-2`}>
        <Input
          value={code}
          inputMode={`numeric`}
          maxLength={6}
          placeholder={`123456`}
          className={`max-w-[160px] font-mono`}
          onChange={(e) => setCode(e.target.value.replace(/\D/g, ""))}
        />
        <Button disabled={code.length !== 6} onClick={enable}>
          {t("twofa.enable")}
        </Button>
      </div>
    </div>
  );
}

export default TwoFactorCard;
