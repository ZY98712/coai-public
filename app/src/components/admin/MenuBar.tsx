import React, { useEffect, useRef } from "react";
import {
  Activity,
  BookCopy,
  CloudCog,
  CreditCard,
  FileClock,
  Gauge,
  GitFork,
  History,
  Radio,
  Settings,
  ShieldAlert,
  Users,
  HandCoins,
  TrendingUp,
  Megaphone,
} from "lucide-react";
import router from "@/router.tsx";
import { useLocation } from "react-router-dom";
import { useTranslation } from "react-i18next";
import { cn } from "@/components/ui/lib/utils.ts";
import { useRiskUnseen } from "@/admin/api/risk.ts";

// The sections of the admin panel. On a computer they fill the left sidebar
// (see AppSidebar); on a phone they are a row of tabs above the page.

export type AdminMenuItem = {
  title: string; // i18n key
  icon: React.ReactElement;
  path: string; // under /admin
  pro?: boolean;
};

export const adminMenuItems: AdminMenuItem[] = [
  { title: "admin.dashboard", icon: <Gauge />, path: "/" },
  { title: "admin.user", icon: <Users />, path: "/users" },
  { title: "admin-risk.title", icon: <ShieldAlert />, path: "/risk" },
  { title: "admin.market.title", icon: <BookCopy />, path: "/market" },
  { title: "admin.broadcast", icon: <Radio />, path: "/broadcast" },
  { title: "admin.channel", icon: <GitFork />, path: "/channel" },
  { title: "admin.prize", icon: <CloudCog />, path: "/charge" },
  { title: "admin.payment", icon: <CreditCard />, path: "/pay" },
  { title: "admin-margin.title", icon: <TrendingUp />, path: "/margin" },
  { title: "admin-source.title", icon: <Megaphone />, path: "/sources" },
  { title: "admin-health.title", icon: <Activity />, path: "/health" },
  { title: "admin.affiliate", icon: <HandCoins />, path: "/affiliate" },
  { title: "admin-record.title", icon: <History />, path: "/record" },
  { title: "admin.settings", icon: <Settings />, path: "/system" },
  { title: "admin.logger.title", icon: <FileClock />, path: "/logger" },
];

export function isAdminPath(pathname: string, path: string): boolean {
  const current = pathname.replace(/\/+$/, "") || "/";
  const target = `/admin${path}`.replace(/\/+$/, "");
  return current === target;
}

export function goAdmin(path: string) {
  return router.navigate(`/admin${path}`);
}

// AdminTabs is the phone's section switcher: a row of chips that scrolls
// sideways, with the current section kept in view.
export function AdminTabs() {
  const { t } = useTranslation();
  const location = useLocation();
  const ref = useRef<HTMLDivElement>(null);
  const unseen = useRiskUnseen(true);

  useEffect(() => {
    const active = ref.current?.querySelector(".admin-tab.active");
    if (active instanceof HTMLElement)
      active.scrollIntoView({ block: "nearest", inline: "center" });
  }, [location.pathname]);

  return (
    <div className={`admin-tabs`} ref={ref}>
      {adminMenuItems.map((item) => (
        <button
          key={item.path}
          className={cn(
            "admin-tab",
            isAdminPath(location.pathname, item.path) && "active",
          )}
          onClick={() => goAdmin(item.path)}
        >
          {React.cloneElement(item.icon, { className: "h-3.5 w-3.5" })}
          <span>{t(item.title)}</span>
          {item.pro && <span className={`admin-pro`}>Pro</span>}
          {item.path === "/risk" && unseen > 0 && (
            <span className={`risk-dot`}>{unseen > 99 ? "99+" : unseen}</span>
          )}
        </button>
      ))}
    </div>
  );
}
