import { Button } from "./ui/button.tsx";
import { useConversationActions, useMessages } from "@/store/chat.ts";
import { CircleDollarSign, MessageSquarePlus, Wallet } from "lucide-react";
import { openWindow } from "@/utils/device.ts";
import { useSelector } from "react-redux";
import { useTranslation } from "react-i18next";
import { selectAuthenticated } from "@/store/auth.ts";
import { quotaSelector } from "@/store/quota.ts";
import router from "@/router.tsx";
import { pricingPage } from "@/components/app/navigation.tsx";

// The shortcuts in the top bar: the balance (opens the top-up page) for
// signed-in users, the price list for visitors, and "new chat" while a
// conversation is open. (This used to link to the upstream GitHub project,
// which customers took for part of the site.)
function ProjectLink() {
  const { t } = useTranslation();
  const messages = useMessages();
  const { toggle } = useConversationActions();
  const auth = useSelector(selectAuthenticated);
  const quota = useSelector(quotaSelector);

  return (
    <>
      {auth ? (
        <Button
          variant="outline"
          size="thin"
          className="rounded-full px-3 tabular-nums"
          title={t("nav.balance")}
          onClick={() => router.navigate("/wallet")}
        >
          <Wallet className={`h-4 w-4 mr-1.5 shrink-0`} />
          {quota.toFixed(2)}
        </Button>
      ) : (
        <Button
          variant="outline"
          size="thin"
          className="rounded-full px-3 hidden sm:inline-flex"
          onClick={() => openWindow(pricingPage)}
        >
          <CircleDollarSign className={`h-4 w-4 mr-1.5 shrink-0`} />
          {t("nav.price")}
        </Button>
      )}
      {messages.length > 0 && (
        <Button
          variant="outline"
          size="icon-md"
          className="rounded-full overflow-hidden"
          title={t("nav.new-chat")}
          onClick={async () => await toggle(-1)}
        >
          <MessageSquarePlus className={`h-4 w-4`} />
        </Button>
      )}
    </>
  );
}

export default ProjectLink;
