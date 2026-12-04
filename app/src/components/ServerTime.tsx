import { useTranslation } from "react-i18next";
import { beijingTime, useServerTime } from "@/utils/time.ts";

type ServerTimeProps = {
  value?: string | null;
  year?: boolean; // false drops "2026-"
  seconds?: boolean;
  className?: string;
};

// ServerTime shows a time from the server in the zone chosen in the
// settings (the device's by default, 19.84); hovering shows it in Beijing
// time when the two differ.
function ServerTime({ value, year, seconds, className }: ServerTimeProps) {
  const { t } = useTranslation();
  const { format, converted } = useServerTime();
  const text = format(value, { year, seconds });
  const beijing = converted ? beijingTime(value) : "";
  return (
    <span
      className={className}
      title={beijing ? t("time-zone.beijing-at", { time: beijing }) : undefined}
    >
      {text}
    </span>
  );
}

export default ServerTime;
