import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useSelector } from "react-redux";
import { Check, Pencil, Plus, Trash2, X } from "lucide-react";

import {
  addMemory,
  clearMemory,
  deleteMemory,
  getMemoryInfo,
  MemoryInfo,
  setMemorySettings,
  updateMemory,
} from "@/api/memory.ts";
import { withNotify } from "@/api/common.ts";
import { selectAuthenticated } from "@/store/auth.ts";
import { useEffectAsync } from "@/utils/hook.ts";
import { Button } from "@/components/ui/button.tsx";
import { Input } from "@/components/ui/input.tsx";
import { Label } from "@/components/ui/label.tsx";
import { Switch } from "@/components/ui/switch.tsx";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select.tsx";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from "@/components/ui/alert-dialog.tsx";

// Account page card: the notes the AI remembers, the memory switches and
// the notes of keys that keep their own memory.
function MemoryManager() {
  const { t } = useTranslation();
  const auth = useSelector(selectAuthenticated);
  const [scope, setScope] = useState<number>(0);
  const [info, setInfo] = useState<MemoryInfo | null>(null);
  const [draft, setDraft] = useState<string>("");
  const [editing, setEditing] = useState<number>(0);
  const [editText, setEditText] = useState<string>("");

  const refresh = async (target: number = scope) => {
    const resp = await getMemoryInfo(target);
    if (resp.status && resp.data) {
      setInfo(resp.data);
    } else if (target !== 0) {
      setScope(0);
      await refresh(0);
    } else {
      withNotify(t, resp);
    }
  };

  useEffectAsync(async () => {
    if (auth) await refresh();
  }, [auth]);

  if (!auth || !info) return null;

  const changeSettings = async (patch: {
    enabled?: boolean;
    main_key?: boolean;
    auto?: boolean;
    recall?: boolean;
  }) => {
    const resp = await setMemorySettings(patch);
    withNotify(t, resp);
    if (resp.status && resp.data) setInfo({ ...info, settings: resp.data });
  };

  const add = async () => {
    if (draft.trim() === "") return;
    const resp = await addMemory(scope, draft);
    withNotify(t, resp);
    if (resp.status) {
      setDraft("");
      await refresh();
    }
  };

  const saveEdit = async () => {
    const resp = await updateMemory(editing, editText);
    withNotify(t, resp);
    if (resp.status) {
      setEditing(0);
      await refresh();
    }
  };

  const remove = async (id: number) => {
    const resp = await deleteMemory(id);
    withNotify(t, resp);
    if (resp.status) await refresh();
  };

  const clear = async () => {
    const resp = await clearMemory(scope);
    withNotify(t, resp, true);
    if (resp.status) await refresh();
  };

  const switchScope = async (value: string) => {
    const next = parseInt(value);
    setScope(next);
    setEditing(0);
    await refresh(next);
  };

  return (
    <div className={`flex flex-col space-y-4`}>
      <p className={`text-sm text-muted-foreground`}>
        {t("memory.description")}
      </p>
      {!info.site_enabled && (
        <p className={`text-sm text-destructive`}>{t("memory.siteDisabled")}</p>
      )}

      <div className={`flex flex-row items-center justify-between space-x-4`}>
        <div className={`flex flex-col`}>
          <Label>{t("memory.enabled")}</Label>
          <p className={`text-xs text-muted-foreground mt-1`}>
            {t("memory.enabledTip")}
          </p>
        </div>
        <Switch
          checked={info.settings.enabled}
          onCheckedChange={(value) => changeSettings({ enabled: value })}
        />
      </div>
      <div className={`flex flex-row items-center justify-between space-x-4`}>
        <div className={`flex flex-col`}>
          <Label>{t("memory.mainKey")}</Label>
          <p className={`text-xs text-muted-foreground mt-1`}>
            {t("memory.mainKeyTip")}
          </p>
        </div>
        <Switch
          checked={info.settings.main_key}
          onCheckedChange={(value) => changeSettings({ main_key: value })}
        />
      </div>
      {info.site_auto !== false && (
        <div className={`flex flex-row items-center justify-between space-x-4`}>
          <div className={`flex flex-col`}>
            <Label>{t("memory.auto")}</Label>
            <p className={`text-xs text-muted-foreground mt-1`}>
              {t("memory.autoTip")}
            </p>
          </div>
          <Switch
            checked={info.settings.auto}
            disabled={!info.settings.enabled}
            onCheckedChange={(value) => changeSettings({ auto: value })}
          />
        </div>
      )}
      {info.site_recall !== false && (
        <div className={`flex flex-row items-center justify-between space-x-4`}>
          <div className={`flex flex-col`}>
            <Label>{t("memory.recall")}</Label>
            <p className={`text-xs text-muted-foreground mt-1`}>
              {t("memory.recallTip")}
            </p>
          </div>
          <Switch
            checked={info.settings.recall}
            disabled={!info.settings.enabled}
            onCheckedChange={(value) => changeSettings({ recall: value })}
          />
        </div>
      )}

      {info.keys.length > 0 && (
        <Select value={scope.toString()} onValueChange={switchScope}>
          <SelectTrigger>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={`0`}>{t("memory.accountScope")}</SelectItem>
            {info.keys.map((key) => (
              <SelectItem key={key.id} value={key.id.toString()}>
                {t("memory.keyScope", { name: key.name })}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      )}

      <div className={`flex flex-col space-y-2`}>
        <div className={`flex flex-row items-center`}>
          <Label>
            {t("memory.notes", {
              count: info.notes.length,
              max: info.max_notes,
            })}
          </Label>
          <div className={`grow`} />
          {info.notes.length > 0 && (
            <AlertDialog>
              <AlertDialogTrigger asChild>
                <Button variant={`outline`} size={`sm`}>
                  {t("memory.clear")}
                </Button>
              </AlertDialogTrigger>
              <AlertDialogContent>
                <AlertDialogHeader>
                  <AlertDialogTitle>{t("memory.clearTitle")}</AlertDialogTitle>
                  <AlertDialogDescription>
                    {t("memory.clearDescription")}
                  </AlertDialogDescription>
                </AlertDialogHeader>
                <AlertDialogFooter>
                  <AlertDialogCancel>{t("cancel")}</AlertDialogCancel>
                  <AlertDialogAction onClick={clear}>
                    {t("confirm")}
                  </AlertDialogAction>
                </AlertDialogFooter>
              </AlertDialogContent>
            </AlertDialog>
          )}
        </div>

        {info.notes.length === 0 ? (
          <p
            className={`text-sm text-muted-foreground border rounded-md p-3 text-center`}
          >
            {t("memory.empty")}
          </p>
        ) : (
          <div className={`flex flex-col border rounded-md divide-y`}>
            {info.notes.map((note) => (
              <div
                key={note.id}
                className={`flex flex-row items-center px-3 py-2 space-x-2`}
              >
                {editing === note.id ? (
                  <>
                    <Input
                      value={editText}
                      maxLength={info.max_length}
                      onChange={(e) => setEditText(e.target.value)}
                      onKeyDown={(e) => e.key === "Enter" && saveEdit()}
                    />
                    <Button size={`icon`} variant={`ghost`} onClick={saveEdit}>
                      <Check className={`h-4 w-4`} />
                    </Button>
                    <Button
                      size={`icon`}
                      variant={`ghost`}
                      onClick={() => setEditing(0)}
                    >
                      <X className={`h-4 w-4`} />
                    </Button>
                  </>
                ) : (
                  <>
                    <p className={`grow text-sm break-all`}>
                      {note.source === "auto" && (
                        <span
                          className={`mr-1.5 inline-block rounded bg-muted px-1.5 py-0.5 text-[11px] text-muted-foreground align-middle`}
                        >
                          {t("memory.autoBadge")}
                        </span>
                      )}
                      {note.content}
                    </p>
                    <Button
                      size={`icon`}
                      variant={`ghost`}
                      className={`shrink-0`}
                      onClick={() => {
                        setEditing(note.id);
                        setEditText(note.content);
                      }}
                    >
                      <Pencil className={`h-4 w-4`} />
                    </Button>
                    <Button
                      size={`icon`}
                      variant={`ghost`}
                      className={`shrink-0`}
                      onClick={() => remove(note.id)}
                    >
                      <Trash2 className={`h-4 w-4`} />
                    </Button>
                  </>
                )}
              </div>
            ))}
          </div>
        )}

        <div className={`flex flex-row items-center space-x-2`}>
          <Input
            value={draft}
            maxLength={info.max_length}
            placeholder={t("memory.addPlaceholder")}
            onChange={(e) => setDraft(e.target.value)}
            onKeyDown={(e) => e.key === "Enter" && add()}
          />
          <Button
            className={`shrink-0 whitespace-nowrap`}
            classNameWrapper={`shrink-0`}
            onClick={add}
          >
            <Plus className={`h-4 w-4 mr-1`} />
            {t("memory.add")}
          </Button>
        </div>
      </div>
    </div>
  );
}

export default MemoryManager;
