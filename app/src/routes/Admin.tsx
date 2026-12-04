import "@/assets/admin/all.less";
import { AdminTabs } from "@/components/admin/MenuBar.tsx";
import { Outlet } from "react-router-dom";
import { useSelector } from "react-redux";
import { selectAdmin, selectInit } from "@/store/auth.ts";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import TwoFactorCard from "@/components/TwoFactorCard.tsx";
import { getTwoFactorStatus } from "@/api/twofa.ts";
import router from "@/router.tsx";
import { useMobile } from "@/utils/device.ts";

// The admin panel. Its sections live in the left sidebar on a computer
// (AppSidebar switches to them under /admin) and in a row of tabs on a phone.
function Admin() {
  const { t } = useTranslation();
  const init = useSelector(selectInit);
  const admin = useSelector(selectAdmin);
  const mobile = useMobile();
  // admins must turn on two-step verification first (19.61)
  const [needTwoFactor, setNeedTwoFactor] = useState(false);

  useEffect(() => {
    if (init && !admin) router.navigate("/");
  }, [init]);

  useEffect(() => {
    if (!init || !admin) return;
    getTwoFactorStatus().then((s) =>
      setNeedTwoFactor(!!s && s.required && !s.enabled),
    );
  }, [init, admin]);

  if (needTwoFactor) {
    return (
      <div className={`home-page flex flex-row flex-1`}>
        <div className={`admin-page`}>
          <div className={`admin-content`}>
            <div className={`admin-main`}>
              <div
                className={`mx-auto mt-8 w-full max-w-xl rounded-xl border p-6`}
              >
                <h2 className={`mb-2 text-lg font-semibold`}>
                  {t("twofa.admin-title")}
                </h2>
                <p className={`mb-4 text-sm text-muted-foreground`}>
                  {t("twofa.admin-desc")}
                </p>
                <TwoFactorCard
                  onEnabled={() => {
                    setNeedTwoFactor(false);
                    window.location.reload();
                  }}
                />
              </div>
            </div>
          </div>
        </div>
      </div>
    );
  }

  return (
    <div className={`home-page flex flex-row flex-1`}>
      <div className={`admin-page`}>
        {mobile && <AdminTabs />}
        <div className={`admin-content`}>
          <div className={`admin-main`}>
            <Outlet />
          </div>
        </div>
      </div>
    </div>
  );
}

export default Admin;
