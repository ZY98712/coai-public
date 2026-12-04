import "@/assets/pages/navbar.less";
import { useTranslation } from "react-i18next";
import { useDispatch, useSelector } from "react-redux";
import { useLocation } from "react-router-dom";
import { selectAuthenticated, validateToken } from "@/store/auth.ts";
import { Button } from "@/components/ui/button.tsx";
import { Menu, SquarePen } from "lucide-react";
import { useEffect } from "react";
import { tokenField } from "@/conf/bootstrap.ts";
import { toggleMenu } from "@/store/menu.ts";
import router from "@/router.tsx";
import { getMemory } from "@/utils/memory.ts";
import { goAuth } from "@/utils/app.ts";
import { appName } from "@/conf/env.ts";
import { refreshQuota } from "@/store/quota.ts";
import { AppDispatch, clearCronJobs, createCronJob } from "@/store";
import { useConversationActions } from "@/store/chat.ts";
import { navItems } from "@/components/app/navigation.tsx";
import MobileModelPicker from "@/components/home/MobileModelPicker.tsx";

// useSession checks the stored login and keeps the balance fresh (runs in
// the page shell, on desktop and phone alike).
export function useSession() {
  const dispatch: AppDispatch = useDispatch();
  useEffect(() => {
    validateToken(dispatch, getMemory(tokenField));
  }, []);
  const auth = useSelector(selectAuthenticated);

  useEffect(() => {
    if (!auth) return;

    const quotaTask = createCronJob(dispatch, refreshQuota, 30, true);
    console.debug(`[cron] register quota fetching task: ${quotaTask}`);

    return () => clearCronJobs([quotaTask]);
  }, [auth]);
}

// NavBar is the phone's top bar, as in the ChatGPT and Claude apps: the
// menu on the left, the model (on the chat) or the page name in the middle,
// a new chat on the right. The balance, account and settings are in the
// menu.
function NavBar() {
  const { t } = useTranslation();
  const dispatch: AppDispatch = useDispatch();
  const auth = useSelector(selectAuthenticated);
  const location = useLocation();
  const { toggle } = useConversationActions();
  const onChat = location.pathname === "/";
  const page = navItems.find(
    (item) =>
      !item.external &&
      item.path !== "/" &&
      (location.pathname === item.path ||
        location.pathname.startsWith(item.path + "/")),
  );

  return (
    <nav className={`navbar m-topbar`}>
      <Button
        size={`icon-md`}
        variant={`ghost`}
        className={`sidebar-button shrink-0`}
        aria-label={t("mobile.menu")}
        onClick={() => dispatch(toggleMenu())}
      >
        <Menu className={`w-5 h-5`} />
      </Button>
      <div className={`m-topbar-title`}>
        {onChat && auth ? (
          <MobileModelPicker variant={`title`} />
        ) : (
          <span className={`truncate text-[15px] font-semibold`}>
            {page ? t(`bar.${page.name}-full`) : appName}
          </span>
        )}
      </div>
      {auth ? (
        <Button
          size={`icon-md`}
          variant={`ghost`}
          className={`shrink-0`}
          aria-label={t("new-chat")}
          title={t("new-chat")}
          onClick={async () => {
            await toggle(-1);
            if (location.pathname !== "/") await router.navigate("/");
          }}
        >
          <SquarePen className={`w-5 h-5`} />
        </Button>
      ) : (
        <Button
          size={`thin`}
          variant={`outline`}
          className={`shrink-0 rounded-full`}
          onClick={goAuth}
        >
          {t("login")}
        </Button>
      )}
    </nav>
  );
}

export default NavBar;
