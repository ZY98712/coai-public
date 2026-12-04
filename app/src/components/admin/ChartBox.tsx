import ModelChart from "@/components/admin/assemblies/ModelChart.tsx";
import { useState } from "react";
import {
  BillingChartResponse,
  ErrorChartResponse,
  ModelChartResponse,
  RequestChartResponse,
  UserTypeChartResponse,
} from "@/admin/types.ts";
import RequestChart from "@/components/admin/assemblies/RequestChart.tsx";
import BillingChart from "@/components/admin/assemblies/BillingChart.tsx";
import ErrorChart from "@/components/admin/assemblies/ErrorChart.tsx";
import { useEffectAsync } from "@/utils/hook.ts";
import {
  getBillingChart,
  getErrorChart,
  getModelChart,
  getRequestChart,
  getUserTypeChart,
} from "@/admin/api/chart.ts";
import ModelUsageChart from "@/components/admin/assemblies/ModelUsageChart.tsx";
import UserTypeChart from "@/components/admin/assemblies/UserTypeChart.tsx";
import { useSelector } from "react-redux";
import { reportZone, timeZoneSelector } from "@/utils/time.ts";

function ChartBox() {
  // days in the admin's own time zone (19.90)
  const tz = reportZone(useSelector(timeZoneSelector));
  const [model, setModel] = useState<ModelChartResponse>({
    date: [],
    value: [],
  });

  const [request, setRequest] = useState<RequestChartResponse>({
    date: [],
    value: [],
  });

  const [billing, setBilling] = useState<BillingChartResponse>({
    date: [],
    value: [],
  });

  const [error, setError] = useState<ErrorChartResponse>({
    date: [],
    value: [],
  });

  const [user, setUser] = useState<UserTypeChartResponse>({
    total: 0,
    normal: 0,
    api_paid: 0,
    basic_plan: 0,
    standard_plan: 0,
    pro_plan: 0,
  });

  useEffectAsync(async () => {
    setModel(await getModelChart(tz));
    setRequest(await getRequestChart(tz));
    setBilling(await getBillingChart(tz));
    setError(await getErrorChart(tz));
    setUser(await getUserTypeChart());
  }, [tz]);

  return (
    <div className={`chart-boxes`}>
      <div className={`chart-box`}>
        <ModelChart labels={model.date} datasets={model.value} />
      </div>
      <div className={`chart-box`}>
        <ModelUsageChart labels={model.date} datasets={model.value} />
      </div>
      <div className={`chart-box`}>
        <BillingChart labels={billing.date} datasets={billing.value} />
      </div>
      <div className={`chart-box`}>
        <UserTypeChart data={user} />
      </div>
      <div className={`chart-box`}>
        <RequestChart labels={request.date} datasets={request.value} />
      </div>
      <div className={`chart-box`}>
        <ErrorChart labels={error.date} datasets={error.value} />
      </div>
    </div>
  );
}

export default ChartBox;
