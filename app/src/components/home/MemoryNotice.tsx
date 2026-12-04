import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useSelector } from "react-redux";
import { useNavigate } from "react-router-dom";

import { getMemoryInfo, setMemorySettings } from "@/api/memory.ts";
import { selectAuthenticated } from "@/store/auth.ts";
import { quotaLoadedSelector, quotaSelector } from "@/store/quota.ts";
import { useEffectAsync } from "@/utils/hook.ts";
import { usePrivacyPending } from "@/utils/privacy.ts";
import { Button } from "@/components/ui/button.tsx";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog.tsx";

// Shown once: memory is on by default, so users are told about it and
// where to turn it off.
function MemoryNotice() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const auth = useSelector(selectAuthenticated);
  const loaded = useSelector(quotaLoadedSelector);
  const quota = useSelector(quotaSelector);
  // New accounts first need to top up (the notice above the input says
  // so); the memory notice waits until there is a balance to use.
  // it also waits for the privacy consent dialog (19.58)
  const privacyPending = usePrivacyPending();
  const ready = auth && loaded && quota > 0 && !privacyPending;
  const [open, setOpen] = useState(false);

  useEffectAsync(async () => {
    if (!ready) return;
    const resp = await getMemoryInfo();
    const info = resp.data;
    if (
      resp.status &&
      info &&
      info.site_enabled &&
      info.settings.enabled &&
      !info.settings.notice_seen
    ) {
      setOpen(true);
    }
  }, [ready]);

  const close = async (manage: boolean) => {
    setOpen(false);
    await setMemorySettings({ notice_seen: true });
    if (manage) navigate("/account");
  };

  return (
    <Dialog open={open} onOpenChange={(value) => !value && close(false)}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("memory.noticeTitle")}</DialogTitle>
          <DialogDescription className={`whitespace-pre-line pt-2`}>
            {t("memory.noticeDescription")}
          </DialogDescription>
        </DialogHeader>
        <DialogFooter className={`gap-2`}>
          <Button variant={`outline`} onClick={() => close(true)}>
            {t("memory.noticeManage")}
          </Button>
          <Button onClick={() => close(false)}>{t("memory.noticeOk")}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export default MemoryNotice;
