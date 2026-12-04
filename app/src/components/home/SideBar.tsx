import { useTranslation } from "react-i18next";
import { useDispatch, useSelector } from "react-redux";
import { selectAuthenticated } from "@/store/auth.ts";
import {
  selectCurrent,
  selectHistory,
  useConversationActions,
  selectHistoryMore,
  appendHistory,
} from "@/store/chat.ts";
import { getConversationPage } from "@/api/history.ts";
import React, { useEffect, useMemo, useState } from "react";
import { ConversationInstance } from "@/api/types.tsx";
import { extractMessage, filterMessage } from "@/utils/processor.ts";
import { copyClipboard } from "@/utils/dom.ts";
import { openWindow } from "@/utils/device.ts";
import { Button } from "@/components/ui/button.tsx";
import { Copy } from "lucide-react";
import ConversationItem from "./ConversationItem.tsx";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog.tsx";
import { getSharedLink, shareConversation } from "@/api/sharing.ts";
import { Input } from "@/components/ui/input.tsx";
import { toast } from "sonner";
import { AnimatePresence, motion } from "framer-motion";

export type Operation = {
  target: ConversationInstance | null;
  type: string;
};

type ConversationListProps = {
  search: string;
  operateConversation: Operation;
  setOperateConversation: (operation: Operation) => void;
};

export function SidebarConversationList({
  search,
  operateConversation,
  setOperateConversation,
}: ConversationListProps) {
  const { t } = useTranslation();
  const { remove } = useConversationActions();
  const auth = useSelector(selectAuthenticated);
  const history: ConversationInstance[] = useSelector(selectHistory);
  const historyMore = useSelector(selectHistoryMore);
  const dispatch = useDispatch();
  const [shared, setShared] = useState<string>("");
  const current = useSelector(selectCurrent);
  const [loadingMore, setLoadingMore] = useState(false);
  // a search looks through all conversations on the server, not only the
  // ones loaded (19.60)
  const [found, setFound] = useState<ConversationInstance[] | null>(null);

  useEffect(() => {
    const query = search.trim();
    if (!auth || query.length === 0) {
      setFound(null);
      return;
    }
    let alive = true;
    const timer = window.setTimeout(async () => {
      const page = await getConversationPage(0, query);
      if (alive) setFound(page.data);
    }, 300);
    return () => {
      alive = false;
      window.clearTimeout(timer);
    };
  }, [search, auth]);

  const loadMore = async () => {
    setLoadingMore(true);
    const page = await getConversationPage(
      history.filter((item) => item.id !== -1).length,
    );
    dispatch(appendHistory(page));
    setLoadingMore(false);
  };

  const filteredHistory = useMemo(() => {
    if (search.trim().length === 0) return history;
    if (found) return found;

    const searchItems = search
      .trim()
      .toLowerCase()
      .split(" ")
      .filter((item) => item.length > 0);

    return history.filter((conversation) => {
      const name = conversation.name.toLowerCase();
      const id = conversation.id.toString();
      return searchItems.every(
        (item) => name.includes(item) || id.includes(item),
      );
    });
  }, [history, search, found]);

  async function handleDelete(e: React.MouseEvent<HTMLButtonElement>) {
    e.preventDefault();
    e.stopPropagation();

    if (await remove(operateConversation?.target?.id || -1))
      toast.success(t("conversation.delete-success"), {
        description: t("conversation.delete-success-prompt"),
      });
    else
      toast.error(t("conversation.delete-failed"), {
        description: t("conversation.delete-failed-prompt"),
      });
    setOperateConversation({ target: null, type: "" });
  }

  async function handleShare(e: React.MouseEvent<HTMLButtonElement>) {
    e.preventDefault();
    e.stopPropagation();

    const resp = await shareConversation(operateConversation?.target?.id || -1);
    if (resp.status) setShared(getSharedLink(resp.data));
    else
      toast.error(t("share.failed"), {
        description: resp.message,
      });

    setOperateConversation({ target: null, type: "" });
  }

  return (
    <>
      <div className={`conversation-list`}>
        <AnimatePresence>
          {filteredHistory.length ? (
            filteredHistory.map((conversation, i) => (
              <motion.div
                key={conversation.id}
                initial={{ opacity: 0, y: 20 }}
                animate={{ opacity: 1, y: 0 }}
                exit={{ opacity: 0, y: -20 }}
                transition={{ duration: 0.3, delay: Math.min(i, 20) * 0.05 }}
              >
                <ConversationItem
                  operate={setOperateConversation}
                  conversation={conversation}
                  current={current}
                />
              </motion.div>
            ))
          ) : (
            <motion.div
              initial={{ opacity: 0, scale: 0.8 }}
              animate={{ opacity: 1, scale: 1 }}
              transition={{ duration: 0.5 }}
              className={`empty text-center px-6`}
            >
              {auth
                ? t("conversation.empty")
                : t("conversation.empty-anonymous")}
            </motion.div>
          )}
        </AnimatePresence>
        {search.trim().length === 0 && historyMore && (
          <button
            className={`mx-auto my-2 block rounded-md px-3 py-1.5 text-xs text-muted-foreground hover:bg-muted`}
            disabled={loadingMore}
            onClick={loadMore}
          >
            {loadingMore
              ? t("conversation.loading-more")
              : t("conversation.load-more")}
          </button>
        )}
      </div>
      <AlertDialog
        open={
          operateConversation.type === "delete" && !!operateConversation.target
        }
        onOpenChange={(open) => {
          if (!open) setOperateConversation({ target: null, type: "" });
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {t("conversation.remove-title")}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {t("conversation.remove-description")}
              <strong className={`conversation-name`}>
                {extractMessage(
                  filterMessage(operateConversation?.target?.name || ""),
                )}
              </strong>
              {t("end")}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("conversation.cancel")}</AlertDialogCancel>
            <AlertDialogAction onClick={handleDelete}>
              {t("conversation.delete")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <AlertDialog
        open={
          operateConversation.type === "share" && !!operateConversation.target
        }
        onOpenChange={(open) => {
          if (!open) setOperateConversation({ target: null, type: "" });
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("share.title")}</AlertDialogTitle>
            <AlertDialogDescription>
              {t("share.description")}
              <strong className={`conversation-name`}>
                {extractMessage(
                  filterMessage(operateConversation?.target?.name || ""),
                )}
              </strong>
              {t("end")}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("conversation.cancel")}</AlertDialogCancel>
            <AlertDialogAction onClick={handleShare}>
              {t("share.title")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <AlertDialog
        open={shared.length > 0}
        onOpenChange={(open) => {
          if (!open) {
            setShared("");
            setOperateConversation({ target: null, type: "" });
          }
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("share.success")}</AlertDialogTitle>
            <AlertDialogDescription>
              <div className={`share-wrapper mt-4 mb-2`}>
                <Input value={shared} />
                <Button
                  variant={`default`}
                  size={`icon`}
                  onClick={async () => {
                    await copyClipboard(shared);
                    toast.success(t("share.copied"), {
                      description: t("share.copied-description"),
                    });
                  }}
                >
                  <Copy className={`h-4 w-4`} />
                </Button>
              </div>
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("close")}</AlertDialogCancel>
            <AlertDialogAction
              onClick={async (e) => {
                e.preventDefault();
                e.stopPropagation();
                openWindow(shared, "_blank");
              }}
            >
              {t("share.view")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  );
}
