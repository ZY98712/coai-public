import { Outlet } from "react-router-dom";
import ErrorBoundary from "@/components/ErrorBoundary.tsx";
import "@/assets/pages/home.less";
import React from "react";
import { cn } from "@/components/ui/lib/utils.ts";
import { useMobile } from "@/utils/device.ts";
import NavBar, { useSession } from "@/components/app/NavBar.tsx";
import AppSidebar from "@/components/app/AppSidebar.tsx";
import PrivacyConsentDialog from "@/components/PrivacyConsentDialog.tsx";

// The page shell. Computer: the left sidebar and the page. Phone (like the
// ChatGPT and Claude apps): a slim top bar (menu, model or page name, new
// chat) and the page; every page is in the menu, which also slides in from
// the left edge. There is no bottom tab bar any more.
function Home() {
  const mobile = useMobile();
  useSession();
  React.useEffect(() => {
    document.documentElement.style.setProperty(
      "--navbar-height",
      mobile ? "3.25rem" : "0px",
    );
  }, [mobile]);

  return (
    <ErrorBoundary>
      {mobile && <NavBar />}
      <div className={cn("main relative", mobile ? "phone" : "desktop")}>
        <AppSidebar />
        <Outlet />
      </div>
      <PrivacyConsentDialog />
    </ErrorBoundary>
  );
}

export default Home;
