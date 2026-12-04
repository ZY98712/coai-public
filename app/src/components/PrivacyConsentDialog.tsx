import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { useDispatch, useSelector } from "react-redux";
import { ShieldCheck } from "lucide-react";
import { toast } from "sonner";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog.tsx";
import { Button } from "@/components/ui/button.tsx";
import ConsentChecks from "@/components/ConsentChecks.tsx";
import { logout, selectAuthenticated } from "@/store/auth.ts";
import { agreePrivacy, getPrivacyStatus } from "@/api/privacy.ts";
import { setPrivacyPending } from "@/utils/privacy.ts";

// PrivacyConsentDialog asks an account that registered before the privacy
// policy (or before its latest version) to agree once (19.58). It cannot be
// closed without agreeing; logging out is the other way out. API keys are
// not affected.
function PrivacyConsentDialog() {
  const { t } = useTranslation();
  const dispatch = useDispatch();
  const auth = useSelector(selectAuthenticated);
  const [open, setOpen] = useState(false);
  const [terms, setTerms] = useState(false);
  const [crossBorder, setCrossBorder] = useState(false);

  useEffect(() => {
    if (!auth) {
      setOpen(false);
      setPrivacyPending(false);
      return;
    }
    let alive = true;
    setPrivacyPending(true);
    getPrivacyStatus().then((resp) => {
      if (!alive) return;
      const ask = resp.status && !resp.agreed;
      setOpen(ask);
      setPrivacyPending(ask);
    });
    return () => {
      alive = false;
    };
  }, [auth]);

  const agree = async () => {
    const resp = await agreePrivacy();
    if (!resp.status) {
      toast.error(t("error"), { description: resp.error });
      return;
    }
    setOpen(false);
    setPrivacyPending(false);
    toast.success(t("privacy.agreed"));
  };

  return (
    <Dialog open={open} onOpenChange={() => {}}>
      <DialogContent
        hideClose
        className={`max-w-[480px]`}
        onEscapeKeyDown={(e) => e.preventDefault()}
        onPointerDownOutside={(e) => e.preventDefault()}
        onInteractOutside={(e) => e.preventDefault()}
      >
        <DialogHeader>
          <DialogTitle className={`flex flex-row items-center gap-2`}>
            <ShieldCheck className={`h-5 w-5 text-primary`} />
            {t("privacy.dialog-title")}
          </DialogTitle>
          <DialogDescription asChild>
            <div className={`flex flex-col gap-2 pt-2 text-sm leading-6`}>
              <p>{t("privacy.dialog-desc1")}</p>
              <p className={`font-medium text-foreground`}>
                {t("privacy.dialog-desc2")}
              </p>
              <p>{t("privacy.dialog-desc3")}</p>
            </div>
          </DialogDescription>
        </DialogHeader>
        <div className={`rounded-lg border bg-muted/30 p-3`}>
          <ConsentChecks
            terms={terms}
            setTerms={setTerms}
            crossBorder={crossBorder}
            setCrossBorder={setCrossBorder}
          />
        </div>
        <div className={`flex flex-row flex-wrap justify-end gap-2`}>
          <Button
            variant={`outline`}
            onClick={() => {
              setOpen(false);
              dispatch(logout());
            }}
          >
            {t("privacy.logout")}
          </Button>
          <Button
            disabled={!terms || !crossBorder}
            loading={true}
            onClick={agree}
          >
            {t("privacy.agree-continue")}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  );
}

export default PrivacyConsentDialog;
