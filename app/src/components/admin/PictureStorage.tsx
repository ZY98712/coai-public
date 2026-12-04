import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { Loader2 } from "lucide-react";
import Paragraph, {
  ParagraphDescription,
  ParagraphFooter,
  ParagraphItem,
  ParagraphSpace,
} from "@/components/Paragraph.tsx";
import { Button } from "@/components/ui/button.tsx";
import { Label } from "@/components/ui/label.tsx";
import { Switch } from "@/components/ui/switch.tsx";
import { toast } from "sonner";
import {
  deleteMediaBackup,
  getMediaStats,
  MediaStats,
  migrateMedia,
  setMediaFiles,
} from "@/admin/api/media.ts";

// Pictures kept as files (19.79): the switch, where the pictures are now,
// moving the pictures of old conversations, and deleting the copy the
// migration kept.

function mb(bytes: number): string {
  return `${(bytes / 1048576).toFixed(1)} MB`;
}

function PictureStorage() {
  const { t } = useTranslation();
  const [stats, setStats] = useState<MediaStats | null>(null);
  const [busy, setBusy] = useState(false);
  const [progress, setProgress] = useState("");

  const load = async () => {
    const res = await getMediaStats();
    if (res.status && res.data) setStats(res.data);
  };
  useEffect(() => {
    load();
  }, []);

  const toggle = async (enabled: boolean) => {
    const res = await setMediaFiles(enabled);
    if (res.status && res.data) setStats(res.data);
    else toast.error(res.error ?? t("admin.media.failed"));
  };

  const migrate = async () => {
    if (busy) return;
    setBusy(true);
    let after = 0;
    let migrated = 0,
      pictures = 0,
      failed = 0,
      from = 0,
      to = 0;
    for (let round = 0; round < 500; round++) {
      const res = await migrateMedia(after);
      if (!res.status || !res.data) {
        toast.error(t("admin.media.failed"), { description: res.error });
        break;
      }
      const r = res.data;
      after = r.after;
      migrated += r.migrated;
      pictures += r.pictures;
      failed += r.failed;
      from += r.bytes_from;
      to += r.bytes_to;
      setProgress(t("admin.media.progress", { migrated, pictures }));
      if (r.done) {
        toast.success(
          t("admin.media.done", {
            migrated,
            pictures,
            from: mb(from),
            to: mb(to),
          }),
          failed > 0
            ? { description: t("admin.media.done-failed", { failed }) }
            : undefined,
        );
        break;
      }
    }
    setProgress("");
    setBusy(false);
    await load();
  };

  const dropBackup = async () => {
    if (!window.confirm(t("admin.media.backup-confirm"))) return;
    const res = await deleteMediaBackup();
    if (res.status && res.data) setStats(res.data);
    else toast.error(res.error ?? t("admin.media.failed"));
  };

  return (
    <Paragraph
      title={t("admin.media.title")}
      configParagraph={true}
      isCollapsed={true}
    >
      <ParagraphDescription border={true}>
        {t("admin.media.tip")}
      </ParagraphDescription>
      {!stats ? (
        <Loader2 className={`h-4 w-4 animate-spin`} />
      ) : (
        <>
          <ParagraphItem>
            <Label>{t("admin.media.enabled")}</Label>
            <Switch checked={stats.enabled} onCheckedChange={toggle} />
          </ParagraphItem>
          <div className={`grid grid-cols-1 gap-2 text-sm sm:grid-cols-3`}>
            <div className={`rounded-md border p-2`}>
              <div className={`text-xs text-muted-foreground`}>
                {t("admin.media.db")}
              </div>
              <div className={`font-medium`}>
                {mb(stats.conversation_bytes)}
              </div>
              <div className={`text-xs text-muted-foreground`}>
                {t("admin.media.db-inline", {
                  count: stats.inline_conversations,
                  size: mb(stats.inline_bytes),
                })}
              </div>
            </div>
            <div className={`rounded-md border p-2`}>
              <div className={`text-xs text-muted-foreground`}>
                {t("admin.media.files")}
              </div>
              <div className={`font-medium`}>{mb(stats.file_bytes)}</div>
              <div className={`text-xs text-muted-foreground`}>
                {t("admin.media.files-count", { count: stats.files })}
              </div>
            </div>
            <div className={`rounded-md border p-2`}>
              <div className={`text-xs text-muted-foreground`}>
                {t("admin.media.backup")}
              </div>
              <div className={`font-medium`}>{mb(stats.backup_bytes)}</div>
              <div className={`text-xs text-muted-foreground`}>
                {t("admin.media.backup-count", { count: stats.backup_rows })}
              </div>
            </div>
          </div>
          <ParagraphDescription>
            {t("admin.media.migrate-tip")}
          </ParagraphDescription>
          {progress && (
            <p className={`text-sm text-muted-foreground`}>{progress}</p>
          )}
          <ParagraphSpace />
          <ParagraphFooter>
            <Button
              size={`sm`}
              variant={`outline`}
              disabled={busy || stats.backup_rows === 0}
              onClick={dropBackup}
            >
              {t("admin.media.backup-delete")}
            </Button>
            <div className={`grow`} />
            <Button
              size={`sm`}
              disabled={
                busy || !stats.enabled || stats.inline_conversations === 0
              }
              onClick={migrate}
            >
              {busy && <Loader2 className={`h-4 w-4 mr-1.5 animate-spin`} />}
              {t("admin.media.migrate")}
            </Button>
          </ParagraphFooter>
        </>
      )}
    </Paragraph>
  );
}

export default PictureStorage;
