import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useDispatch } from "react-redux";
import { toast } from "sonner";
import { Copy, Download, Ticket } from "lucide-react";

import {
  AgentCode,
  AgentInfo,
  generateAgentCodes,
  getAgentCodes,
  getAgentInfo,
} from "@/api/affiliate.ts";
import { withNotify } from "@/api/common.ts";
import { refreshQuota } from "@/store/quota.ts";
import { AppDispatch } from "@/store";
import { useEffectAsync } from "@/utils/hook.ts";
import { copyClipboard } from "@/utils/dom.ts";
import { Button } from "@/components/ui/button.tsx";
import { Input } from "@/components/ui/input.tsx";
import { Label } from "@/components/ui/label.tsx";
import { Badge } from "@/components/ui/badge.tsx";
import { Textarea } from "@/components/ui/textarea.tsx";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table.tsx";
import ServerTime from "@/components/ServerTime.tsx";

function AgentBox() {
  const { t } = useTranslation();
  const dispatch: AppDispatch = useDispatch();
  const [info, setInfo] = useState<AgentInfo | null>(null);
  const [count, setCount] = useState("10");
  const [quota, setQuota] = useState("100");
  const [generated, setGenerated] = useState<string[]>([]);
  const [codes, setCodes] = useState<AgentCode[]>([]);
  const [filter, setFilter] = useState("");
  const [page, setPage] = useState(0);
  const [total, setTotal] = useState(0);

  const loadCodes = async (state = filter, p = page) => {
    const res = await getAgentCodes(state, p);
    if (res.status) {
      setCodes(res.data ?? []);
      setTotal(res.total);
    }
  };

  useEffectAsync(async () => {
    const res = await getAgentInfo();
    if (res.status && res.data) {
      setInfo(res.data);
      if (res.data.is_agent) await loadCodes("", 0);
    }
  }, []);

  if (!info || !info.is_agent) return null;

  const discount = info.discount ?? 1;
  const n = parseInt(count) || 0;
  const q = parseInt(quota) || 0;
  const cost = Math.round(n * q * discount * 10000) / 10000;

  const generate = async () => {
    const res = await generateAgentCodes(n, q);
    withNotify(t, res, true);
    if (!res.status) return;
    setGenerated(res.data ?? []);
    dispatch(refreshQuota());
    setPage(0);
    await loadCodes(filter, 0);
  };

  const exportText = generated.join("\n");
  const download = () => {
    const blob = new Blob([exportText + "\n"], { type: "text/plain" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `codes-${q}-${Date.now()}.txt`;
    a.click();
    URL.revokeObjectURL(url);
  };

  return (
    <div
      className={`w-full border rounded-lg p-4 bg-background flex flex-col space-y-4 mb-4`}
    >
      <div className={`flex flex-row items-center`}>
        <Ticket className={`h-5 w-5 mr-2`} />
        <h3 className={`font-medium`}>{t("agent.title")}</h3>
        <Badge className={`ml-2`}>
          {t("agent.discount", { discount: Math.round(discount * 100) / 10 })}
        </Badge>
        {!info.enabled && (
          <Badge variant={`outline`} className={`ml-2`}>
            {t("agent.disabled")}
          </Badge>
        )}
      </div>
      <p className={`text-sm text-muted-foreground`}>
        {t("agent.description")}
      </p>
      {(info.locked_points ?? 0) > 0 && (
        <p
          className={`rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:text-amber-200`}
        >
          {t("agent.locked", { points: info.locked_points })}
        </p>
      )}

      <div className={`grid grid-cols-2 gap-3`}>
        <div className={`flex flex-col space-y-1.5`}>
          <Label>{t("agent.count")}</Label>
          <Input
            value={count}
            inputMode={`numeric`}
            onChange={(e) => setCount(e.target.value.replace(/\D/g, ""))}
          />
        </div>
        <div className={`flex flex-col space-y-1.5`}>
          <Label>{t("agent.quota")}</Label>
          <Input
            value={quota}
            inputMode={`numeric`}
            onChange={(e) => setQuota(e.target.value.replace(/\D/g, ""))}
          />
        </div>
      </div>
      <p className={`text-xs text-muted-foreground -mt-2`}>
        {t("agent.cost", {
          cost,
          value: n * q,
          max: info.max_codes,
        })}
      </p>
      <Button
        disabled={!info.enabled || n < 1 || q < 1}
        loading={true}
        onClick={generate}
      >
        {t("agent.generate")}
      </Button>

      {generated.length > 0 && (
        <div className={`flex flex-col space-y-2`}>
          <Label>{t("agent.generated", { count: generated.length })}</Label>
          <Textarea
            readOnly
            rows={5}
            value={exportText}
            className={`font-mono text-xs`}
          />
          <div className={`flex flex-row gap-2`}>
            <Button
              variant={`outline`}
              size={`sm`}
              onClick={async () => {
                await copyClipboard(exportText);
                toast.success(t("agent.copied"));
              }}
            >
              <Copy className={`h-4 w-4 mr-1`} />
              {t("agent.copy")}
            </Button>
            <Button variant={`outline`} size={`sm`} onClick={download}>
              <Download className={`h-4 w-4 mr-1`} />
              {t("agent.download")}
            </Button>
          </div>
        </div>
      )}

      <div className={`flex flex-row flex-wrap gap-2`}>
        {["", "unused", "used"].map((state) => (
          <Button
            key={state}
            size={`sm`}
            variant={filter === state ? `default` : `outline`}
            onClick={() => {
              setFilter(state);
              setPage(0);
              loadCodes(state, 0);
            }}
          >
            {t(`agent.filter-${state || "all"}`)}
          </Button>
        ))}
      </div>
      <div className={`w-full overflow-x-auto`}>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className={`whitespace-nowrap`}>
                {t("agent.code")}
              </TableHead>
              <TableHead className={`whitespace-nowrap`}>
                {t("agent.points")}
              </TableHead>
              <TableHead className={`whitespace-nowrap`}>
                {t("agent.state")}
              </TableHead>
              <TableHead className={`whitespace-nowrap`}>
                {t("agent.time")}
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {codes.map((c) => (
              <TableRow key={c.code}>
                <TableCell className={`font-mono text-xs whitespace-nowrap`}>
                  {c.code}
                </TableCell>
                <TableCell>{c.quota}</TableCell>
                <TableCell className={`whitespace-nowrap`}>
                  {c.used ? (
                    <Badge variant={`outline`}>{t("agent.used")}</Badge>
                  ) : (
                    <Badge>{t("agent.unused")}</Badge>
                  )}
                </TableCell>
                <TableCell className={`whitespace-nowrap`}>
                  <ServerTime value={c.created_at} />
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
        {codes.length === 0 && (
          <p className={`text-sm text-muted-foreground text-center py-4`}>
            {t("agent.no-codes")}
          </p>
        )}
      </div>
      {total > 50 && (
        <div className={`flex flex-row items-center justify-end gap-2`}>
          <span className={`text-xs text-muted-foreground`}>
            {page + 1} / {Math.ceil(total / 50)}
          </span>
          <Button
            size={`sm`}
            variant={`outline`}
            disabled={page === 0}
            onClick={() => {
              setPage(page - 1);
              loadCodes(filter, page - 1);
            }}
          >
            {t("agent.prev")}
          </Button>
          <Button
            size={`sm`}
            variant={`outline`}
            disabled={(page + 1) * 50 >= total}
            onClick={() => {
              setPage(page + 1);
              loadCodes(filter, page + 1);
            }}
          >
            {t("agent.next")}
          </Button>
        </div>
      )}
    </div>
  );
}

export default AgentBox;
