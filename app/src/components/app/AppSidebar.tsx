import React, { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { useDispatch, useSelector } from "react-redux";
import { useLocation } from "react-router-dom";
import {
  ArrowLeft,
  BookOpen,
  PanelLeftClose,
  PanelLeftOpen,
  Plus,
  Search,
  Settings2,
} from "lucide-react";
import { cn } from "@/components/ui/lib/utils.ts";
import { Button } from "@/components/ui/button.tsx";
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from "@/components/ui/tooltip.tsx";
import Icon from "@/components/utils/Icon.tsx";
import Avatar from "@/components/Avatar.tsx";
import MenuBar from "@/components/app/MenuBar.tsx";
import ThemeToggle from "@/components/ThemeProvider.tsx";
import {
  navItems,
  NavItem,
  openNavItem,
} from "@/components/app/navigation.tsx";
import {
  Operation,
  SidebarConversationList,
} from "@/components/home/SideBar.tsx";
import { KnowledgeDialog } from "@/components/home/KnowledgeManager.tsx";
import {
  adminMenuItems,
  goAdmin,
  isAdminPath,
} from "@/components/admin/MenuBar.tsx";
import {
  selectAdmin,
  selectAuthenticated,
  selectUsername,
} from "@/store/auth.ts";
import { selectCurrent, useConversationActions } from "@/store/chat.ts";
import { selectMenu, setMenu } from "@/store/menu.ts";
import { openDialog } from "@/store/settings.ts";
import { quotaSelector } from "@/store/quota.ts";
import { infoRegisterQuotaSelector } from "@/store/info.ts";
import { appLogo, appName } from "@/conf/env.ts";
import { useEffectAsync } from "@/utils/hook.ts";
import {
  getBooleanMemory,
  getNumberMemory,
  setBooleanMemory,
} from "@/utils/memory.ts";
import { useMobile } from "@/utils/device.ts";
import { useRiskUnseen } from "@/admin/api/risk.ts";
import { goAuth } from "@/utils/app.ts";
import router from "@/router.tsx";
import { toast } from "sonner";

// The left sidebar (desktop) or drawer (phone): new chat, search, the pages
// of the site, recent conversations and the account. On desktop it folds
// into a narrow column of icons.

function isActive(current: string, path: string): boolean {
  if (path === "/") return current === "/";
  return current === path || current.startsWith(path + "/");
}

type EntryProps = {
  icon: React.ReactElement;
  label: string;
  active?: boolean;
  collapsed: boolean;
  badge?: string;
  dot?: number; // a red count (unseen risk alerts)
  onClick: () => void;
};

function Entry({
  icon,
  label,
  active,
  collapsed,
  badge,
  dot,
  onClick,
}: EntryProps) {
  const button = (
    <button
      className={cn(
        "relative flex w-full items-center gap-2.5 rounded-lg px-2.5 py-1.5 text-sm text-foreground/80 transition-colors hover:bg-sidebar-hover",
        active && "bg-sidebar-active font-medium text-foreground",
        collapsed && "justify-center px-0 py-2",
      )}
      onClick={onClick}
      aria-label={label}
    >
      <Icon icon={icon} className={`h-4 w-4 shrink-0 stroke-[1.85]`} />
      {!collapsed && <span className={`truncate`}>{label}</span>}
      {!collapsed && badge && (
        <span className={`admin-pro ml-auto`}>{badge}</span>
      )}
      {!!dot && dot > 0 && (
        <span
          className={cn("risk-dot", collapsed ? "risk-dot-corner" : "ml-auto")}
        >
          {dot > 99 ? "99+" : dot}
        </span>
      )}
    </button>
  );
  if (!collapsed) return button;
  return (
    <TooltipProvider delayDuration={100}>
      <Tooltip>
        <TooltipTrigger asChild>{button}</TooltipTrigger>
        <TooltipContent side={`right`} className={`z-[100]`}>
          {label}
        </TooltipContent>
      </Tooltip>
    </TooltipProvider>
  );
}

function SidebarBody({
  collapsed,
  mobile,
  onCollapse,
}: {
  collapsed: boolean;
  mobile: boolean;
  onCollapse: () => void;
}) {
  const { t } = useTranslation();
  const dispatch = useDispatch();
  const location = useLocation();
  const admin = useSelector(selectAdmin);
  const riskUnseen = useRiskUnseen(admin);
  const auth = useSelector(selectAuthenticated);
  const username = useSelector(selectUsername);
  const quota = useSelector(quotaSelector);
  const gift = useSelector(infoRegisterQuotaSelector);
  const current = useSelector(selectCurrent);
  const { refresh, toggle } = useConversationActions();
  const [search, setSearch] = useState("");
  const [knowledge, setKnowledge] = useState(false);
  const [operation, setOperation] = useState<Operation>({
    target: null,
    type: "",
  });

  // the conversation list (once per page load), back to the last one open
  useEffectAsync(async () => {
    if (!auth) return;
    const resp = await refresh();
    const store = getNumberMemory("history_conversation", -1);
    if (current === store || store === -1) return;
    if (!resp.map((item) => item.id).includes(store)) return;
    await toggle(store);
  }, [auth]);

  const close = () => mobile && dispatch(setMenu(false));
  const go = (item: Pick<NavItem, "path" | "external">) => {
    close();
    openNavItem(item);
  };

  const pages = navItems.filter((item) => !item.admin || admin);
  const internal = pages.filter((item) => !item.external);
  const external = pages.filter((item) => item.external);
  // under /admin the sidebar lists the sections of the admin panel instead
  const inAdmin = admin && location.pathname.startsWith("/admin");

  return (
    <div className={`flex h-full flex-col gap-1 overflow-hidden p-2`}>
      <div
        className={cn(
          "flex items-center gap-2 px-1.5 pb-1 pt-0.5",
          collapsed && "flex-col px-0",
        )}
      >
        <img
          src={appLogo}
          alt=""
          className={`h-8 w-8 shrink-0 cursor-pointer rounded-lg`}
          onClick={() => go({ path: "/" })}
        />
        {!collapsed && (
          <span className={`truncate text-[15px] font-semibold`}>
            {appName}
          </span>
        )}
        {!mobile && (
          <Button
            variant={`ghost`}
            size={`icon-sm`}
            className={cn("text-muted-foreground", !collapsed && "ml-auto")}
            classNameWrapper={cn(!collapsed && "ml-auto")}
            title={collapsed ? t("sidebar.expand") : t("sidebar.collapse")}
            onClick={onCollapse}
          >
            {collapsed ? (
              <PanelLeftOpen className={`h-4 w-4`} />
            ) : (
              <PanelLeftClose className={`h-4 w-4`} />
            )}
          </Button>
        )}
      </div>

      {inAdmin ? (
        <>
          <Entry
            icon={<ArrowLeft />}
            label={t("sidebar.back")}
            collapsed={collapsed}
            onClick={() => go({ path: "/" })}
          />
          {!collapsed && (
            <div className={`px-2.5 pb-1 pt-2 text-xs text-muted-foreground`}>
              {t("sidebar.admin")}
            </div>
          )}
          <div
            className={cn(
              "flex min-h-0 flex-1 flex-col gap-0.5 overflow-y-auto",
              collapsed && "mt-1 border-t pt-1",
            )}
          >
            {adminMenuItems.map((item) => (
              <Entry
                key={item.path}
                icon={item.icon}
                label={t(item.title)}
                badge={item.pro ? "Pro" : undefined}
                dot={item.path === "/risk" ? riskUnseen : undefined}
                active={isAdminPath(location.pathname, item.path)}
                collapsed={collapsed}
                onClick={() => {
                  close();
                  goAdmin(item.path);
                }}
              />
            ))}
          </div>
        </>
      ) : (
        <>
          <Entry
            icon={<Plus />}
            label={t("new-chat")}
            collapsed={collapsed}
            onClick={async () => {
              await toggle(-1);
              close();
              if (location.pathname !== "/") await router.navigate("/");
            }}
          />

          {!collapsed && auth && (
            <div className={`relative my-1`}>
              <Search
                className={`absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground`}
              />
              <input
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder={t("conversation.search")}
                className={`h-8 w-full rounded-lg border bg-background/60 pl-8 pr-2 text-sm outline-none placeholder:text-muted-foreground focus:border-primary/50`}
              />
            </div>
          )}

          <div className={`flex flex-col gap-0.5`}>
            {internal.map((item) => (
              <React.Fragment key={item.name}>
                <Entry
                  icon={item.icon}
                  label={t(`bar.${item.name}-full`)}
                  active={isActive(location.pathname, item.path)}
                  collapsed={collapsed}
                  dot={item.admin ? riskUnseen : undefined}
                  onClick={() => go(item)}
                />
                {item.name === "ppt" && (
                  <Entry
                    icon={<BookOpen />}
                    label={t("knowledge.title")}
                    collapsed={collapsed}
                    onClick={() => {
                      if (!auth) {
                        toast(t("login-require"), {
                          action: { label: t("login"), onClick: goAuth },
                        });
                        return;
                      }
                      close();
                      setKnowledge(true);
                    }}
                  />
                )}
              </React.Fragment>
            ))}
            {external.map((item) => (
              <Entry
                key={item.name}
                icon={item.icon}
                label={t(`bar.${item.name}-full`)}
                collapsed={collapsed}
                onClick={() => go(item)}
              />
            ))}
          </div>

          {!collapsed && auth ? (
            <div
              className={`app-sidebar-recent mt-2 flex min-h-0 flex-1 flex-col`}
            >
              <div className={`px-2.5 pb-1 text-xs text-muted-foreground`}>
                {t("sidebar.recent")}
              </div>
              <div className={`min-h-0 flex-1 overflow-y-auto`}>
                <SidebarConversationList
                  search={search}
                  operateConversation={operation}
                  setOperateConversation={setOperation}
                />
              </div>
            </div>
          ) : (
            <div className={`flex-1`} />
          )}
        </>
      )}

      <div
        className={cn(
          "flex items-center gap-1.5 border-t pt-2",
          collapsed && "flex-col",
        )}
      >
        {auth ? (
          <>
            <MenuBar>
              <button
                className={`shrink-0 overflow-hidden rounded-full`}
                aria-label={username}
              >
                <Avatar
                  username={username}
                  className={`h-8 w-8 rounded-full`}
                />
              </button>
            </MenuBar>
            {!collapsed && (
              <button
                className={`flex min-w-0 flex-1 flex-col items-start text-left leading-tight`}
                onClick={() => go({ path: "/wallet" })}
                title={t("nav.balance")}
              >
                <span className={`max-w-full truncate text-sm`}>
                  {username}
                </span>
                <span className={`text-xs font-medium text-primary`}>
                  {quota.toFixed(2)} {t("sidebar.points")}
                </span>
              </button>
            )}
          </>
        ) : (
          !collapsed && (
            <div className={`flex flex-1 gap-1.5`}>
              <Button
                size={`sm`}
                variant={`outline`}
                className={`flex-1`}
                classNameWrapper={`flex-1`}
                onClick={goAuth}
              >
                {t("login")}
              </Button>
              <Button
                size={`sm`}
                className={`flex-1 whitespace-nowrap`}
                classNameWrapper={`flex-1`}
                onClick={() => go({ path: "/register" })}
              >
                {gift > 0
                  ? t("auth.register-gift-short", { quota: gift })
                  : t("auth.register-free-short")}
              </Button>
            </div>
          )
        )}
        <Button
          size={`icon-sm`}
          variant={`ghost`}
          title={t("nav.settings")}
          onClick={() => {
            close();
            dispatch(openDialog());
          }}
        >
          <Settings2 className={`h-4 w-4`} />
        </Button>
        <ThemeToggle className={`h-8 w-8 border-0 bg-transparent`} />
      </div>
      <KnowledgeDialog open={knowledge} setOpen={setKnowledge} />
    </div>
  );
}

// Phones: swipe right to open the menu, left to close it (as in the ChatGPT
// app). Swipes that start on something that scrolls sideways (code, tables),
// in a text box, or while a panel is open are left alone.
function useSwipeMenu(
  enabled: boolean,
  open: boolean,
  setOpen: (o: boolean) => void,
) {
  useEffect(() => {
    if (!enabled) return;
    let start: { x: number; y: number; t: number } | null = null;
    const ignored = (el: EventTarget | null): boolean => {
      let node = el as HTMLElement | null;
      while (node && node !== document.body) {
        if (
          node.tagName === "TEXTAREA" ||
          node.tagName === "INPUT" ||
          node.tagName === "PRE" ||
          node.tagName === "TABLE" ||
          node.getAttribute?.("role") === "dialog" ||
          node.dataset?.noSwipe !== undefined
        )
          return true;
        if (node.scrollWidth > node.clientWidth + 2) {
          const style = window.getComputedStyle(node);
          if (style.overflowX === "auto" || style.overflowX === "scroll")
            return true;
        }
        node = node.parentElement;
      }
      return false;
    };
    const onStart = (e: TouchEvent) => {
      if (e.touches.length !== 1) return (start = null);
      const touch = e.touches[0];
      start =
        (!open && ignored(e.target)) ||
        document.querySelector(".mobile-sheet[aria-hidden='false']")
          ? null
          : { x: touch.clientX, y: touch.clientY, t: Date.now() };
    };
    const onEnd = (e: TouchEvent) => {
      if (!start) return;
      const touch = e.changedTouches[0];
      const dx = touch.clientX - start.x;
      const dy = Math.abs(touch.clientY - start.y);
      const quick = Date.now() - start.t < 600;
      start = null;
      if (!quick || dy > Math.abs(dx) * 0.6) return;
      if (!open && dx > 70) setOpen(true);
      else if (open && dx < -60) setOpen(false);
    };
    document.addEventListener("touchstart", onStart, { passive: true });
    document.addEventListener("touchend", onEnd, { passive: true });
    return () => {
      document.removeEventListener("touchstart", onStart);
      document.removeEventListener("touchend", onEnd);
    };
  }, [enabled, open]);
}

function AppSidebar() {
  const mobile = useMobile();
  const dispatch = useDispatch();
  const open = useSelector(selectMenu);
  useSwipeMenu(mobile, open, (o) => dispatch(setMenu(o)));
  const [collapsed, setCollapsed] = useState(() =>
    getBooleanMemory("sidebar_collapsed", false),
  );
  const toggleCollapsed = () => {
    setCollapsed(!collapsed);
    setBooleanMemory("sidebar_collapsed", !collapsed);
  };

  if (mobile) {
    return (
      <>
        <div
          className={cn(
            "fixed inset-0 z-[60] bg-black/40 transition-opacity",
            open ? "opacity-100" : "pointer-events-none opacity-0",
          )}
          onClick={() => dispatch(setMenu(false))}
        />
        <aside
          className={cn(
            "fixed inset-y-0 left-0 z-[61] w-[82%] max-w-[300px] border-r bg-sidebar shadow-xl transition-transform duration-200",
            open ? "translate-x-0" : "-translate-x-full",
          )}
          style={{
            paddingTop: "env(safe-area-inset-top)",
            paddingBottom: "env(safe-area-inset-bottom)",
          }}
        >
          <SidebarBody collapsed={false} mobile={true} onCollapse={() => {}} />
        </aside>
      </>
    );
  }

  return (
    <aside
      className={cn(
        "app-sidebar h-full shrink-0 border-r bg-sidebar transition-[width] duration-200",
        collapsed ? "w-[60px]" : "w-[264px]",
      )}
    >
      <SidebarBody
        collapsed={collapsed}
        mobile={false}
        onCollapse={toggleCollapsed}
      />
    </aside>
  );
}

export default AppSidebar;
