import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useDispatch, useSelector } from "react-redux";
import { UserX } from "lucide-react";
import { toast } from "sonner";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog.tsx";
import { Button } from "@/components/ui/button.tsx";
import { Input } from "@/components/ui/input.tsx";
import { Label } from "@/components/ui/label.tsx";
import AccountCard from "@/components/home/AccountCard.tsx";
import { logout, selectAdmin } from "@/store/auth.ts";
import { quotaSelector } from "@/store/quota.ts";
import { deleteAccount } from "@/api/privacy.ts";
import router from "@/router.tsx";

// DeleteAccount is the self-service account deletion at the bottom of the
// account page (19.58): the password and the word "注销" are asked for; the
// points left are given up (the dialog says so first).
function DeleteAccount() {
  const { t } = useTranslation();
  const dispatch = useDispatch();
  const admin = useSelector(selectAdmin);
  const quota = useSelector(quotaSelector);
  const [open, setOpen] = useState(false);
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");

  if (admin) return null;

  const submit = async () => {
    const resp = await deleteAccount(password, confirm);
    if (!resp.status) {
      toast.error(t("error"), { description: resp.error });
      return;
    }
    setOpen(false);
    dispatch(logout());
    toast.success(t("privacy.deleted"));
    await router.navigate("/");
  };

  return (
    <AccountCard
      title={"privacy.delete-title"}
      description={t("privacy.delete-card")}
      icon={<UserX />}
    >
      <div className={`flex flex-row flex-wrap items-center gap-3 px-1`}>
        <p className={`grow text-xs text-muted-foreground`}>
          <a
            className={`underline underline-offset-4`}
            href={`/privacy.html`}
            target={`_blank`}
            rel={`noreferrer`}
          >
            {t("privacy.policy")}
          </a>
        </p>
        <Button
          variant={`destructive`}
          size={`sm`}
          onClick={() => {
            setPassword("");
            setConfirm("");
            setOpen(true);
          }}
        >
          {t("privacy.delete-button")}
        </Button>
      </div>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent className={`max-w-[460px]`}>
          <DialogHeader>
            <DialogTitle>{t("privacy.delete-title")}</DialogTitle>
            <DialogDescription asChild>
              <div className={`flex flex-col gap-2 pt-2 text-sm leading-6`}>
                <p className={`font-medium text-destructive`}>
                  {t("privacy.delete-points", {
                    quota: (quota || 0).toFixed(2),
                  })}
                </p>
                <p>{t("privacy.delete-what")}</p>
                <p>{t("privacy.delete-refund")}</p>
              </div>
            </DialogDescription>
          </DialogHeader>
          <div className={`flex flex-col gap-2`}>
            <Label>{t("privacy.delete-password")}</Label>
            <Input
              type={`password`}
              autoComplete={`current-password`}
              value={password}
              onChange={(e) => setPassword(e.target.value)}
            />
            <Label className={`mt-1`}>{t("privacy.delete-confirm")}</Label>
            <Input
              value={confirm}
              placeholder={`注销`}
              onChange={(e) => setConfirm(e.target.value)}
            />
          </div>
          <div className={`flex flex-row justify-end gap-2`}>
            <Button variant={`outline`} onClick={() => setOpen(false)}>
              {t("cancel")}
            </Button>
            <Button
              variant={`destructive`}
              loading={true}
              disabled={password.length === 0 || confirm.trim() !== "注销"}
              onClick={submit}
            >
              {t("privacy.delete-submit")}
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    </AccountCard>
  );
}

export default DeleteAccount;
