import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { Loader2, RotateCw } from "lucide-react";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table.tsx";
import { Button } from "@/components/ui/button.tsx";
import { cn } from "@/components/ui/lib/utils.ts";
import { withNotify } from "@/api/common.ts";
import {
  CSPMode,
  getSecurity,
  saveSecurity,
  SecurityState,
} from "@/admin/api/security.ts";

// The pages' security policy (19.77): which scripts the browser may run.
// "report" changes nothing for users and lists what would be blocked;
// "enforce" blocks it.

const modes: CSPMode[] = ["off", "report", "enforce"];

function SecurityPolicy() {
  const { t } = useTranslation();
  const [state, setState] = useState<SecurityState | null>(null);
  const [saving, setSaving] = useState(false);

  const load = async () => setState(await getSecurity());
  useEffect(() => {
    load();
  }, []);

  if (!state) return <Loader2 className={`h-4 w-4 animate-spin`} />;

  const choose = async (csp: CSPMode) => {
    if (saving || csp === state.csp) return;
    setSaving(true);
    const resp = await saveSecurity({ csp });
    setSaving(false);
    withNotify(t, resp, true);
    if (resp.status) await load();
  };

  const clear = async () => {
    const resp = await saveSecurity({ clear: true });
    if (resp.status) await load();
  };

  return (
    <div className={`flex flex-col space-y-4`}>
      <div className={`flex flex-row flex-wrap gap-2`}>
        {modes.map((mode) => (
          <Button
            key={mode}
            variant={state.csp === mode ? "default" : "outline"}
            disabled={saving}
            onClick={() => choose(mode)}
          >
            {t(`admin-security.mode-${mode}`)}
          </Button>
        ))}
      </div>
      <p className={`text-sm text-muted-foreground leading-6`}>
        {t(`admin-security.mode-${state.csp}-tip`)}
      </p>
      <div className={`flex flex-row items-center gap-2`}>
        <div className={`font-medium text-sm`}>
          {t("admin-security.reports", { count: state.reports.length })}
        </div>
        <Button
          variant={`ghost`}
          size={`icon`}
          className={`ml-auto h-8 w-8`}
          onClick={load}
          aria-label={t("admin-security.refresh")}
        >
          <RotateCw className={`h-4 w-4`} />
        </Button>
        {state.reports.length > 0 && (
          <Button variant={`outline`} size={`sm`} onClick={clear}>
            {t("admin-security.clear")}
          </Button>
        )}
      </div>
      {state.reports.length === 0 ? (
        <p className={`text-sm text-muted-foreground`}>
          {t("admin-security.no-reports")}
        </p>
      ) : (
        <div className={`w-full overflow-x-auto`}>
          <Table className={`min-w-[640px]`}>
            <TableHeader>
              <TableRow>
                <TableHead>{t("admin-security.col-what")}</TableHead>
                <TableHead>{t("admin-security.col-page")}</TableHead>
                <TableHead className={`text-right`}>
                  {t("admin-security.col-count")}
                </TableHead>
                <TableHead>{t("admin-security.col-last")}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {state.reports.map((r, i) => (
                <TableRow key={`${r.directive}-${r.blocked}-${r.page}-${i}`}>
                  <TableCell className={`max-w-[320px]`}>
                    <div className={`font-mono text-xs break-all`}>
                      {r.directive} ← {r.blocked || "-"}
                    </div>
                    {(r.source || r.sample) && (
                      <div
                        className={cn(
                          "text-xs text-muted-foreground break-all mt-0.5",
                        )}
                      >
                        {[r.source, r.sample].filter(Boolean).join(" · ")}
                      </div>
                    )}
                    {r.browsers && r.browsers.length > 0 && (
                      <div className={`text-xs text-muted-foreground mt-0.5`}>
                        {t("admin-security.browsers", {
                          list: r.browsers.join("、"),
                        })}
                      </div>
                    )}
                  </TableCell>
                  <TableCell className={`text-xs break-all`}>
                    {r.page}
                  </TableCell>
                  <TableCell className={`text-right`}>{r.count}</TableCell>
                  <TableCell className={`text-xs whitespace-nowrap`}>
                    {r.last}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}
    </div>
  );
}

export default SecurityPolicy;
