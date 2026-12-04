import { mobile } from "@/utils/device.ts";
import { filterMessage } from "@/utils/processor.ts";
import { setMenu } from "@/store/menu.ts";
import {
  FileDown,
  FileText,
  Loader2,
  MessageSquare,
  MessagesSquare,
  MoreHorizontal,
  PencilLine,
  Pin,
  PinOff,
  Share2,
  Trash2,
} from "lucide-react";
import { exportConversation, pinConversation } from "@/api/history.ts";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu.tsx";
import { useDispatch } from "react-redux";
import { useTranslation } from "react-i18next";
import router from "@/router.tsx";
import { ConversationInstance } from "@/api/types.tsx";
import { useRef, useState } from "react";
import { toast } from "sonner";
import { useConversationActions } from "@/store/chat.ts";
import { cn } from "@/components/ui/lib/utils.ts";
import PopupDialog, { popupTypes } from "@/components/PopupDialog.tsx";
import { withNotify } from "@/api/common.ts";
import Clickable from "@/components/ui/clickable.tsx";

type ConversationItemProps = {
  conversation: ConversationInstance;
  current: number;
  operate: (conversation: {
    target: ConversationInstance;
    type: string;
  }) => void;
};
function ConversationItem({
  conversation,
  current,
  operate,
}: ConversationItemProps) {
  const dispatch = useDispatch();
  const { toggle, prefetch } = useConversationActions();
  const { t } = useTranslation();
  const { rename, refresh } = useConversationActions();

  // pin / unpin (19.80): the list is read again, pinned ones first
  const togglePin = async () => {
    const resp = await pinConversation(conversation.id, !conversation.pinned);
    if (!resp.status) {
      toast.error(t("conversation.pin-failed"), { description: resp.error });
      return;
    }
    await refresh();
  };

  const doExport = async (format: "md" | "docx") => {
    const resp = await exportConversation(conversation.id, format);
    if (!resp.status)
      toast.error(t("conversation.export-failed"), { description: resp.error });
  };
  const [open, setOpen] = useState(false);
  const [offset, setOffset] = useState(0);

  const [editDialog, setEditDialog] = useState(false);
  // opening: the conversation is being loaded after a click (shown at once,
  // so a slow load of a long conversation does not look like a missed tap)
  const [opening, setOpening] = useState(false);
  const hover = useRef<number | null>(null);

  const loading = conversation.id <= 0;

  return (
    <Clickable
      tapScale={0.975}
      tapDuration={0.01}
      className={cn(
        "conversation",
        (current === conversation.id || opening) && "active",
      )}
      onMouseEnter={() => {
        hover.current = window.setTimeout(() => prefetch(conversation.id), 150);
      }}
      onMouseLeave={() => {
        if (hover.current) window.clearTimeout(hover.current);
      }}
      onClick={async (e) => {
        const target = e.target as HTMLElement;
        if (
          target.classList.contains("delete") ||
          target.parentElement?.classList.contains("delete")
        )
          return;
        if (opening) return;
        setOpening(true);
        try {
          await toggle(conversation.id);
        } catch {
          toast.error(t("conversation.load-failed"));
          return;
        } finally {
          setOpening(false);
        }
        if (mobile) dispatch(setMenu(false));
        if (window.location.pathname !== "/") await router.navigate("/");
      }}
      onContextMenu={(e) => {
        e.preventDefault();
        e.stopPropagation();
        setOpen(true);
      }}
    >
      {opening ? (
        <Loader2
          className={`h-6 w-6 p-1 mr-1 text-secondary animate-spin shrink-0`}
        />
      ) : (
        <MessageSquare
          className={`h-6 w-6 p-1 mr-1 text-secondary bg-input/25 rounded-sm`}
        />
      )}
      <div className={`flex min-w-0 flex-1 flex-col`}>
        <div className={`title flex items-center`}>
          {conversation.pinned && (
            <Pin
              className={`h-3 w-3 mr-1 shrink-0 text-primary`}
              aria-label={t("conversation.pinned")}
            />
          )}
          <span className={`truncate`}>{filterMessage(conversation.name)}</span>
        </div>
        {conversation.snippet && (
          <div
            className={`mx-1 truncate text-xs text-muted-foreground`}
            title={conversation.snippet}
          >
            {conversation.snippet}
          </div>
        )}
      </div>
      <DropdownMenu
        open={open}
        onOpenChange={(state: boolean) => {
          setOpen(state);
          if (state) setOffset(new Date().getTime());
        }}
      >
        <DropdownMenuTrigger
          className={`flex flex-row outline-none`}
          onClick={(e) => {
            e.preventDefault();
            e.stopPropagation();
          }}
        >
          <div className={cn("id", loading && "loading")}>
            {loading ? (
              <Loader2 className={`mr-0.5 h-4 w-4 animate-spin`} />
            ) : (
              <MoreHorizontal className={`h-4 w-4 mr-0.5`} />
            )}
          </div>
        </DropdownMenuTrigger>
        <DropdownMenuContent align={`end`}>
          <DropdownMenuLabel
            className={`inline-flex conversation-id text-left py-0.5 w-full`}
          >
            {conversation.id}

            <MessagesSquare
              className={`inline h-3.5 w-3.5 ml-auto translate-y-0.5 text-secondary`}
            />
          </DropdownMenuLabel>
          <DropdownMenuSeparator />
          <PopupDialog
            title={t("conversation.edit-title")}
            open={editDialog}
            setOpen={setEditDialog}
            type={popupTypes.Text}
            name={t("title")}
            defaultValue={conversation.name}
            onSubmit={async (name) => {
              const resp = await rename(conversation.id, name);
              withNotify(t, resp, true);
              if (!resp.status) return false;

              setEditDialog(false);
              return true;
            }}
          />
          <DropdownMenuItem
            onClick={(e) => {
              // prevent click event from opening the dropdown menu
              if (offset + 500 > new Date().getTime()) return;

              e.preventDefault();
              e.stopPropagation();

              setEditDialog(true);
            }}
          >
            <PencilLine className={`h-4 w-4 mx-1`} />
            {t("conversation.edit-title")}
          </DropdownMenuItem>
          <DropdownMenuItem
            onClick={async (e) => {
              e.preventDefault();
              e.stopPropagation();
              setOpen(false);
              await togglePin();
            }}
          >
            {conversation.pinned ? (
              <PinOff className={`h-4 w-4 mx-1`} />
            ) : (
              <Pin className={`h-4 w-4 mx-1`} />
            )}
            {t(conversation.pinned ? "conversation.unpin" : "conversation.pin")}
          </DropdownMenuItem>
          <DropdownMenuItem
            onClick={async (e) => {
              e.preventDefault();
              e.stopPropagation();
              setOpen(false);
              await doExport("md");
            }}
          >
            <FileText className={`h-4 w-4 mx-1`} />
            {t("conversation.export-md")}
          </DropdownMenuItem>
          <DropdownMenuItem
            onClick={async (e) => {
              e.preventDefault();
              e.stopPropagation();
              setOpen(false);
              await doExport("docx");
            }}
          >
            <FileDown className={`h-4 w-4 mx-1`} />
            {t("conversation.export-docx")}
          </DropdownMenuItem>
          <DropdownMenuItem
            onClick={(e) => {
              e.preventDefault();
              e.stopPropagation();
              operate({ target: conversation, type: "share" });

              setOpen(false);
            }}
          >
            <Share2 className={`h-4 w-4 mx-1`} />
            {t("share.share-conversation")}
          </DropdownMenuItem>
          <DropdownMenuItem
            onClick={(e) => {
              e.preventDefault();
              e.stopPropagation();
              operate({ target: conversation, type: "delete" });

              setOpen(false);
            }}
          >
            <Trash2 className={`h-4 w-4 mx-1`} />
            {t("conversation.delete-conversation")}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </Clickable>
  );
}

export default ConversationItem;
