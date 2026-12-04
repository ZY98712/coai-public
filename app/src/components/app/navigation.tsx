import React from "react";
import {
  CircleDollarSign,
  Download,
  KeyRound,
  LibraryBig,
  MessageCircle,
  Presentation,
  Shield,
  User,
  Wallet,
} from "lucide-react";
import router from "@/router.tsx";
import { openWindow } from "@/utils/device.ts";

// The pages of the site, in the order the side bar (bottom bar on phones)
// and the avatar menu show them. Labels are "bar.<name>" (short) and
// "bar.<name>-full" (menu).
export type NavItem = {
  icon: React.ReactElement;
  path: string;
  name: string;
  // admin: only shown to admins. external: a static page opened in a new
  // tab. desktopOnly: left out of the phone bottom bar (still in the menu).
  admin?: boolean;
  external?: boolean;
  desktopOnly?: boolean;
};

export const pricingPage = "/pricing.html";
export const downloadPage = "/download.html";

// inApp: the page is shown inside the CoAI Windows or Android app (no
// "download the app" entry there).
export const inApp =
  typeof window !== "undefined" &&
  (/CoAIApp\//.test(navigator.userAgent) ||
    "__TAURI__" in window ||
    "__TAURI_IPC__" in window ||
    "__TAURI_METADATA__" in window);

export const navItems: NavItem[] = [
  { icon: <MessageCircle />, path: "/", name: "chat" },
  { icon: <LibraryBig />, path: "/model", name: "model" },
  { icon: <Presentation />, path: "/ppt", name: "ppt" },
  { icon: <Wallet />, path: "/wallet", name: "wallet" },
  { icon: <KeyRound />, path: "/key", name: "api" },
  { icon: <User />, path: "/account", name: "account" },
  { icon: <Shield />, path: "/admin", name: "admin", admin: true },
  {
    icon: <CircleDollarSign />,
    path: pricingPage,
    name: "price",
    external: true,
    desktopOnly: true,
  },
  ...(inApp
    ? []
    : [
        {
          icon: <Download />,
          path: downloadPage,
          name: "download",
          external: true,
          desktopOnly: true,
        },
      ]),
];

export async function openNavItem(item: Pick<NavItem, "path" | "external">) {
  if (item.external) {
    openWindow(item.path);
    return;
  }
  await router.navigate(item.path);
}
