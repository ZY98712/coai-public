import { useTranslation } from "react-i18next";
import { useDispatch, useSelector } from "react-redux";
import {
  logout,
  selectAdmin,
  selectAuthenticated,
  selectUsername,
} from "@/store/auth.ts";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu.tsx";
import { Button } from "@/components/ui/button.tsx";
import router from "@/router.tsx";
import React from "react";
import Icon from "@/components/utils/Icon.tsx";
import {
  navItems,
  NavItem,
  openNavItem,
} from "@/components/app/navigation.tsx";

type MenuBarProps = {
  children: React.ReactNode;
  className?: string;
};

const BarItem = ({ item }: { item: NavItem }) => {
  const { t } = useTranslation();

  return (
    <DropdownMenuItem onClick={() => openNavItem(item)}>
      <Icon icon={item.icon} className={`w-4 h-4 mr-1.5`} />
      {t(`bar.${item.name}-full`)}
    </DropdownMenuItem>
  );
};

function MenuBar({ children, className }: MenuBarProps) {
  const { t } = useTranslation();
  const dispatch = useDispatch();
  const auth = useSelector(selectAuthenticated);
  const username = useSelector(selectUsername);
  const admin = useSelector(selectAdmin);

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>{children}</DropdownMenuTrigger>
      <DropdownMenuContent className={className} align={`end`}>
        {auth ? (
          <>
            <DropdownMenuLabel className={`username`}>
              {username}
            </DropdownMenuLabel>
            <DropdownMenuSeparator />
            {navItems
              .filter((item) => !item.admin || admin)
              .map((item) => (
                <BarItem key={item.name} item={item} />
              ))}
            <DropdownMenuSeparator />
            <DropdownMenuItem asChild>
              <Button
                size={`sm`}
                className={`action-button`}
                onClick={() => dispatch(logout())}
              >
                {t("logout")}
              </Button>
            </DropdownMenuItem>
          </>
        ) : (
          <DropdownMenuItem asChild>
            <Button
              size={`sm`}
              className={`h-max w-full cursor-pointer`}
              onClick={() => router.navigate("/login")}
            >
              {t("login")}
            </Button>
          </DropdownMenuItem>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

export default MenuBar;
