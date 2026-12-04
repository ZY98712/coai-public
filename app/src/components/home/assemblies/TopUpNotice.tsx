import { useSelector } from "react-redux";
import { useTranslation } from "react-i18next";
import { KeyRound, Wallet } from "lucide-react";
import { selectAuthenticated } from "@/store/auth.ts";
import {
  frozenSelector,
  quotaLoadedSelector,
  quotaSelector,
} from "@/store/quota.ts";
import { Button } from "@/components/ui/button.tsx";
import router from "@/router.tsx";

// TopUpNotice tells a signed-in user with no balance (a new account, most
// often) that models need points first, with the way to top up and to the
// API page.
function TopUpNotice() {
  const { t } = useTranslation();
  const auth = useSelector(selectAuthenticated);
  const loaded = useSelector(quotaLoadedSelector);
  const quota = useSelector(quotaSelector);
  const frozen = useSelector(frozenSelector);

  if (!auth || !loaded || !(quota <= 0) || frozen > 0) return null;

  return (
    <div
      className={`flex flex-row flex-wrap items-center gap-x-2 gap-y-1.5 rounded-md border border-sky-500/40 bg-sky-500/10 px-3 py-1.5 text-xs text-sky-900 dark:text-sky-100`}
    >
      <Wallet className={`h-3.5 w-3.5 shrink-0`} />
      <span className={`flex-1 min-w-[12rem]`}>{t("topup.notice")}</span>
      <div className={`flex flex-row gap-1.5`}>
        <Button
          size={`default-xs`}
          className={`h-6`}
          onClick={() => router.navigate("/wallet")}
        >
          <Wallet className={`h-3.5 w-3.5 mr-1`} />
          {t("topup.go")}
        </Button>
        <Button
          variant={`outline`}
          size={`default-xs`}
          className={`h-6`}
          onClick={() => router.navigate("/key")}
        >
          <KeyRound className={`h-3.5 w-3.5 mr-1`} />
          {t("topup.api")}
        </Button>
      </div>
    </div>
  );
}

export default TopUpNotice;
