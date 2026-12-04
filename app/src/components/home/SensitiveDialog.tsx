import { useTranslation } from "react-i18next";
import { useDispatch } from "react-redux";
import { ShieldAlert } from "lucide-react";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog.tsx";
import { Button } from "@/components/ui/button.tsx";
import { SensitiveFound } from "@/utils/sensitive.ts";
import { setSensitiveCheck } from "@/store/settings.ts";

// SensitiveDialog asks before a message with ID card, phone or bank card
// numbers is sent to AI providers abroad (19.58).

type SensitiveDialogProps = {
  found: SensitiveFound | null;
  onCancel: () => void;
  onSend: () => void;
};

function SensitiveDialog({ found, onCancel, onSend }: SensitiveDialogProps) {
  const { t } = useTranslation();
  const dispatch = useDispatch();
  const kinds: string[] = [];
  if (found?.id) kinds.push(t("privacy.kind-id", { count: found.id }));
  if (found?.phone) kinds.push(t("privacy.kind-phone", { count: found.phone }));
  if (found?.card) kinds.push(t("privacy.kind-card", { count: found.card }));

  return (
    <Dialog open={!!found} onOpenChange={(open) => !open && onCancel()}>
      <DialogContent className={`max-w-[440px]`}>
        <DialogHeader>
          <DialogTitle className={`flex flex-row items-center gap-2`}>
            <ShieldAlert className={`h-5 w-5 text-amber-500`} />
            {t("privacy.sensitive-title")}
          </DialogTitle>
          <DialogDescription asChild>
            <div className={`flex flex-col gap-2 pt-2 text-sm leading-6`}>
              <p className={`font-medium text-foreground`}>
                {t("privacy.sensitive-found", { kinds: kinds.join("、") })}
              </p>
              <p>{t("privacy.sensitive-desc")}</p>
            </div>
          </DialogDescription>
        </DialogHeader>
        <div className={`flex flex-row flex-wrap items-center gap-2`}>
          <button
            className={`text-xs text-muted-foreground underline underline-offset-4`}
            onClick={() => {
              dispatch(setSensitiveCheck(false));
              onSend();
            }}
          >
            {t("privacy.sensitive-never")}
          </button>
          <div className={`grow`} />
          <Button variant={`outline`} onClick={onSend}>
            {t("privacy.sensitive-send")}
          </Button>
          <Button onClick={onCancel}>{t("privacy.sensitive-edit")}</Button>
        </div>
      </DialogContent>
    </Dialog>
  );
}

export default SensitiveDialog;
