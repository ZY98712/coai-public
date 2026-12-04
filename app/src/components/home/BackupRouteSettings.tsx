import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Switch } from "@/components/ui/switch.tsx";
import { Label } from "@/components/ui/label.tsx";
import { getBackupRoute, saveBackupRoute } from "@/api/route.ts";
import { useEffectAsync } from "@/utils/hook.ts";
import { withNotify } from "@/api/common.ts";

// BackupRouteSettings: whether Claude requests may go to the backup lines
// (Amazon Bedrock, Google Vertex AI) when Claude's own service fails (19.64).
function BackupRouteSettings() {
  const { t } = useTranslation();
  const [backup, setBackup] = useState<boolean | null>(null);

  useEffectAsync(async () => {
    const resp = await getBackupRoute();
    if (resp.status) setBackup(resp.backup ?? true);
  }, []);

  if (backup === null) return null;

  const toggle = async (value: boolean) => {
    setBackup(value);
    const resp = await saveBackupRoute(value);
    if (!resp.status) {
      setBackup(!value);
      withNotify(t, resp);
    }
  };

  return (
    <div className={`flex flex-col gap-3 px-1`}>
      <div className={`flex flex-row items-start gap-3`}>
        <Switch id={`backup-route`} checked={backup} onCheckedChange={toggle} />
        <div className={`flex flex-col gap-0.5`}>
          <Label htmlFor={`backup-route`} className={`text-sm`}>
            {t("backup-route.switch")}
          </Label>
          <span className={`text-xs text-muted-foreground`}>
            {t("backup-route.switch-desc")}
          </span>
        </div>
      </div>
      <p className={`text-xs text-muted-foreground`}>
        {t("backup-route.note")}
      </p>
    </div>
  );
}

export default BackupRouteSettings;
