import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useDispatch } from "react-redux";
import { Label } from "@/components/ui/label.tsx";
import { Switch } from "@/components/ui/switch.tsx";
import { Button } from "@/components/ui/button.tsx";
import { useEffectAsync } from "@/utils/hook.ts";
import { withNotify } from "@/api/common.ts";
import {
  getSavingSettings,
  setSavingSettings,
  SavingSettings,
} from "@/api/saving.ts";
import { openDialog } from "@/store/settings.ts";

// SavingManager: the account-level saving switch (hour-long cache after a
// pause) and a pointer to the chat page's own saving settings.
function SavingManager() {
  const { t } = useTranslation();
  const dispatch = useDispatch();
  const [settings, setSettings] = useState<SavingSettings | null>(null);

  useEffectAsync(async () => {
    const res = await getSavingSettings();
    if (res.status && res.data) setSettings(res.data);
  }, []);

  if (!settings) return null;

  const change = async (long_cache: boolean) => {
    const res = await setSavingSettings({ long_cache });
    withNotify(t, res);
    if (res.status && res.data) setSettings(res.data);
  };

  return (
    <div className={`flex flex-col space-y-4`}>
      <div className={`flex flex-row items-center justify-between space-x-4`}>
        <div className={`flex flex-col`}>
          <Label>{t("saving.long-cache")}</Label>
          <p className={`text-xs text-muted-foreground mt-1`}>
            {t("saving.long-cache-tip")}
          </p>
        </div>
        <Switch checked={settings.long_cache} onCheckedChange={change} />
      </div>
      <div className={`flex flex-row items-center justify-between space-x-4`}>
        <p className={`text-xs text-muted-foreground`}>
          {t("saving.chat-settings")}
        </p>
        <Button
          size={`sm`}
          variant={`outline`}
          className={`shrink-0 whitespace-nowrap`}
          classNameWrapper={`shrink-0`}
          onClick={() => dispatch(openDialog())}
        >
          {t("saving.open-settings")}
        </Button>
      </div>
      <a
        className={`text-xs text-primary underline underline-offset-4`}
        href={`/pricing.html#save`}
        target={`_blank`}
        rel={`noreferrer`}
      >
        {t("saving.guide")}
      </a>
    </div>
  );
}

export default SavingManager;
