import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Switch } from "@/components/ui/switch.tsx";
import { Label } from "@/components/ui/label.tsx";
import {
  getNoticeSettings,
  NoticeSettings as Settings,
  saveNoticeSettings,
} from "@/api/notice.ts";
import { useEffectAsync } from "@/utils/hook.ts";
import { withNotify } from "@/api/common.ts";

// NoticeSettings: the two reminder emails (19.61), on by default.
function NoticeSettings() {
  const { t } = useTranslation();
  const [settings, setSettings] = useState<Settings | null>(null);

  useEffectAsync(async () => {
    const resp = await getNoticeSettings();
    if (resp.status && resp.data) setSettings(resp.data);
  }, []);

  if (!settings) return null;

  const toggle = async (key: keyof Settings, value: boolean) => {
    const next = { ...settings, [key]: value };
    setSettings(next);
    const resp = await saveNoticeSettings(next);
    if (!resp.status) {
      setSettings(settings);
      withNotify(t, resp);
    }
  };

  const row = (key: keyof Settings) => (
    <div className={`flex flex-row items-start gap-3`}>
      <Switch
        id={`notice-${key}`}
        checked={settings[key]}
        onCheckedChange={(value) => toggle(key, value)}
      />
      <div className={`flex flex-col gap-0.5`}>
        <Label htmlFor={`notice-${key}`} className={`text-sm`}>
          {t(`notice.${key}`)}
        </Label>
        <span className={`text-xs text-muted-foreground`}>
          {t(`notice.${key}-desc`)}
        </span>
      </div>
    </div>
  );

  return (
    <div className={`flex flex-col gap-3 px-1`}>
      {row("low")}
      {row("expiry")}
      <p className={`text-xs text-muted-foreground`}>{t("notice.note")}</p>
    </div>
  );
}

export default NoticeSettings;
