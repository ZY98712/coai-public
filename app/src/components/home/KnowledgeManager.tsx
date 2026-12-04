import { useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { useDispatch, useSelector } from "react-redux";
import { toast } from "sonner";
import { BookOpen, FileText, Loader2, Trash, Upload } from "lucide-react";
import { Switch } from "@/components/ui/switch.tsx";
import { Label } from "@/components/ui/label.tsx";
import { Button } from "@/components/ui/button.tsx";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog.tsx";
import { ChatAction } from "@/components/home/assemblies/ChatAction.tsx";
import { knowledgeSelector, setKnowledge } from "@/store/settings.ts";
import { selectAuthenticated } from "@/store/auth.ts";
import { goAuth } from "@/utils/app.ts";
import { useEffectAsync } from "@/utils/hook.ts";
import { quickBlobParser } from "@/api/file.ts";
import { isB64Image } from "@/utils/base.ts";
import {
  addKnowledge,
  deleteKnowledge,
  KnowledgeList,
  listKnowledge,
} from "@/api/knowledge.ts";
import ServerTime from "@/components/ServerTime.tsx";

// "我的知识库": upload documents once, turn on the switch, ask. The
// passages most related to each question go to the AI with their file
// names, so it can say where an answer comes from.

const Accept =
  ".pdf,.doc,.docx,.txt,.md,.markdown,.csv,.xls,.xlsx,.ppt,.pptx,.json,.html,.htm,.xml,.yaml,.yml";

function formatChars(chars: number): string {
  return chars >= 10000 ? `${(chars / 10000).toFixed(1)} 万字` : `${chars} 字`;
}

export function KnowledgePanel() {
  const { t } = useTranslation();
  const dispatch = useDispatch();
  const enabled = useSelector(knowledgeSelector);
  const [list, setList] = useState<KnowledgeList | null>(null);
  const [busy, setBusy] = useState("");
  const input = useRef<HTMLInputElement>(null);

  const refresh = async () => {
    const res = await listKnowledge();
    if (res.status && res.data) setList(res.data);
    else if (!res.status) toast.error(res.error || t("request-failed"));
  };

  useEffectAsync(refresh, []);

  const upload = async (files: File[]) => {
    for (const file of files) {
      setBusy(file.name);
      try {
        const content = await quickBlobParser(file, {
          id: "knowledge",
          ocr_model: false,
          vision_model: false,
          reverse_model: false,
        });
        if (isB64Image(content) || content.trim().length === 0) {
          toast.error(t("knowledge.no-text", { file: file.name }));
          continue;
        }
        const res = await addKnowledge(file.name, content);
        if (!res.status || !res.data) {
          toast.error(t("knowledge.add-failed", { file: file.name }), {
            description: res.error,
          });
          continue;
        }
        toast.success(t("knowledge.added", { file: file.name }), {
          description: t("knowledge.added-desc", {
            chars: formatChars(res.data.chars),
            quota: (res.data.quota ?? 0).toFixed(3),
          }),
        });
        if (!enabled) dispatch(setKnowledge(true));
      } catch (e) {
        toast.error(t("knowledge.add-failed", { file: file.name }), {
          description: e instanceof Error ? e.message : String(e),
        });
      }
    }
    setBusy("");
    await refresh();
  };

  const remove = async (id: number, name: string) => {
    if (!window.confirm(t("knowledge.delete-confirm", { file: name }))) return;
    const res = await deleteKnowledge(id);
    if (!res.status) toast.error(res.error || t("request-failed"));
    await refresh();
  };

  return (
    <div className={`flex flex-col gap-3 text-sm`}>
      <ol
        className={`list-decimal pl-5 text-xs text-muted-foreground space-y-1 leading-relaxed`}
      >
        <li>{t("knowledge.step1")}</li>
        <li>{t("knowledge.step2")}</li>
        <li>{t("knowledge.step3")}</li>
      </ol>

      <div className={`flex flex-row items-center justify-between gap-4`}>
        <div className={`flex flex-col`}>
          <Label htmlFor="knowledge-switch">{t("knowledge.use")}</Label>
          <p className={`text-xs text-muted-foreground mt-1`}>
            {t("knowledge.use-tip")}
          </p>
        </div>
        <Switch
          id="knowledge-switch"
          checked={enabled}
          onCheckedChange={(v) => dispatch(setKnowledge(v))}
        />
      </div>

      <div className={`flex flex-row items-center gap-2`}>
        <Button
          size={`sm`}
          className={`whitespace-nowrap`}
          disabled={!!busy}
          onClick={() => input.current?.click()}
        >
          {busy ? (
            <Loader2 className={`h-4 w-4 mr-1.5 animate-spin`} />
          ) : (
            <Upload className={`h-4 w-4 mr-1.5`} />
          )}
          {busy ? t("knowledge.indexing") : t("knowledge.upload")}
        </Button>
        <span className={`text-xs text-muted-foreground truncate`}>
          {busy ||
            (list
              ? t("knowledge.count", {
                  count: list.docs.length,
                  max: list.max_docs,
                })
              : "")}
        </span>
        <input
          ref={input}
          type="file"
          accept={Accept}
          multiple
          className={`hidden`}
          onChange={(e) => {
            const files = Array.from(e.target.files || []);
            e.target.value = "";
            if (files.length) upload(files);
          }}
        />
      </div>

      {list && list.docs.length > 0 && (
        <div className={`flex flex-col divide-y rounded-md border`}>
          {list.docs.map((doc) => (
            <div
              key={doc.id}
              className={`flex flex-row items-center gap-2 px-2.5 py-1.5`}
            >
              <FileText className={`h-4 w-4 shrink-0 text-muted-foreground`} />
              <div className={`flex flex-col min-w-0 grow`}>
                <span className={`truncate`}>{doc.name}</span>
                <span className={`text-xs text-muted-foreground`}>
                  {formatChars(doc.chars)} ·{" "}
                  <ServerTime value={doc.created_at} />
                </span>
              </div>
              <Button
                size={`icon-sm`}
                variant={`ghost`}
                className={`shrink-0`}
                classNameWrapper={`shrink-0`}
                onClick={() => remove(doc.id, doc.name)}
              >
                <Trash className={`h-4 w-4`} />
              </Button>
            </div>
          ))}
        </div>
      )}

      <div
        className={`rounded-md bg-muted p-2.5 text-xs leading-relaxed text-muted-foreground`}
      >
        <p className={`font-medium text-foreground mb-1`}>
          {t("knowledge.cost-title")}
        </p>
        <p>{t("knowledge.cost-index")}</p>
        <p>{t("knowledge.cost-ask")}</p>
        <p>{t("knowledge.cost-tip")}</p>
        <p className={`mt-1`}>{t("knowledge.api-tip")}</p>
      </div>
    </div>
  );
}

export function KnowledgeAction() {
  const { t } = useTranslation();
  const enabled = useSelector(knowledgeSelector);
  const auth = useSelector(selectAuthenticated);
  const [open, setOpen] = useState(false);

  return (
    <>
      <ChatAction
        text={enabled ? t("knowledge.action-on") : t("knowledge.action")}
        active={enabled && auth}
        onClick={() => {
          if (!auth) {
            toast(t("login-require"), {
              description: t("knowledge.login"),
              action: { label: t("login"), onClick: goAuth },
            });
            return;
          }
          setOpen(true);
        }}
      >
        <BookOpen />
      </ChatAction>
      <KnowledgeDialog open={open} setOpen={setOpen} />
    </>
  );
}

export function KnowledgeDialog({
  open,
  setOpen,
}: {
  open: boolean;
  setOpen: (open: boolean) => void;
}) {
  const { t } = useTranslation();
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogContent className={`flex-dialog max-w-lg`}>
        <DialogHeader>
          <DialogTitle className={`flex flex-row items-center`}>
            <BookOpen className={`h-4 w-4 mr-2`} />
            {t("knowledge.title")}
          </DialogTitle>
        </DialogHeader>
        <div className={`max-h-[70vh] overflow-y-auto pr-1`}>
          <KnowledgePanel />
        </div>
      </DialogContent>
    </Dialog>
  );
}
