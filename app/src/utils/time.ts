import { useSelector } from "react-redux";
import type { RootState } from "@/store/index.ts";

// Times from the server (19.84). The server keeps and sends its times as
// Beijing time without a zone ("2026-11-22 10:00:00"; China has one zone
// and no daylight saving), so a visitor abroad saw them hours off. They are
// now shown in the time zone of the device by default; the settings can
// switch back to Beijing time. Dates alone ("2026-11-22", the days of the
// reports) stay as they are: those days are counted in Beijing time.

export type TimeZoneMode = "device" | "beijing";

export const BeijingZone = "Asia/Shanghai";
const BeijingOffset = 8 * 60; // minutes east of UTC

const noZone =
  /^(\d{4})-(\d{2})-(\d{2})[ T](\d{2}):(\d{2})(?::(\d{2}))?(?:\.\d+)?$/;
const withZone =
  /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}(?::\d{2})?(?:\.\d+)?(?:Z|[+-]\d{2}:?\d{2})$/i;

// parseServerTime reads a server time; null when it is not one (a date
// alone, empty, or something else).
export function parseServerTime(value?: string | null): Date | null {
  if (!value) return null;
  const text = value.trim();
  const m = noZone.exec(text);
  if (m) {
    const [, y, mo, d, h, mi, s] = m;
    const utc = Date.UTC(+y, +mo - 1, +d, +h, +mi, s ? +s : 0);
    return new Date(utc - BeijingOffset * 60000);
  }
  if (withZone.test(text)) {
    const date = new Date(text);
    return isNaN(date.getTime()) ? null : date;
  }
  return null;
}

// deviceZone is the device's time zone name, e.g. "America/New_York".
export function deviceZone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || "";
  } catch {
    return "";
  }
}

// deviceIsBeijing: the device shows the same clock as Beijing right now.
export function deviceIsBeijing(at: Date = new Date()): boolean {
  return -at.getTimezoneOffset() === BeijingOffset;
}

// deviceOffsetText describes the device's zone against Beijing, e.g.
// { zone: "America/New_York", hours: -13 } (hours the device is ahead).
export function deviceOffsetHours(at: Date = new Date()): number {
  return (-at.getTimezoneOffset() - BeijingOffset) / 60;
}

type FormatOptions = {
  seconds?: boolean; // default: as many as the input has
  year?: boolean; // default true; false drops "2026-"
};

function pad(n: number): string {
  return String(n).padStart(2, "0");
}

// formatInZone writes "2026-11-22 10:00(:00)" in the given zone ("" for
// the device's).
function formatInZone(
  date: Date,
  zone: string,
  seconds: boolean,
  year: boolean,
) {
  let y: number, mo: number, d: number, h: number, mi: number, s: number;
  if (zone) {
    const parts: Record<string, string> = {};
    try {
      new Intl.DateTimeFormat("en-US", {
        timeZone: zone,
        hourCycle: "h23",
        year: "numeric",
        month: "2-digit",
        day: "2-digit",
        hour: "2-digit",
        minute: "2-digit",
        second: "2-digit",
      })
        .formatToParts(date)
        .forEach((p) => (parts[p.type] = p.value));
      [y, mo, d, h, mi, s] = [
        +parts.year,
        +parts.month,
        +parts.day,
        +parts.hour % 24,
        +parts.minute,
        +parts.second,
      ];
    } catch {
      // no time zone data: Beijing is a fixed UTC+8
      const shifted = new Date(date.getTime() + BeijingOffset * 60000);
      [y, mo, d, h, mi, s] = [
        shifted.getUTCFullYear(),
        shifted.getUTCMonth() + 1,
        shifted.getUTCDate(),
        shifted.getUTCHours(),
        shifted.getUTCMinutes(),
        shifted.getUTCSeconds(),
      ];
    }
  } else {
    [y, mo, d, h, mi, s] = [
      date.getFullYear(),
      date.getMonth() + 1,
      date.getDate(),
      date.getHours(),
      date.getMinutes(),
      date.getSeconds(),
    ];
  }
  const day = year ? `${y}-${pad(mo)}-${pad(d)}` : `${pad(mo)}-${pad(d)}`;
  const time = seconds
    ? `${pad(h)}:${pad(mi)}:${pad(s)}`
    : `${pad(h)}:${pad(mi)}`;
  return `${day} ${time}`;
}

// serverTime shows a server time in the chosen zone; anything that is not
// a server time comes back unchanged.
export function serverTime(
  value: string | null | undefined,
  mode: TimeZoneMode,
  options: FormatOptions = {},
): string {
  if (!value) return value ?? "";
  const date = parseServerTime(value);
  if (!date) return value;
  const seconds = options.seconds ?? /:\d{2}:\d{2}/.test(value);
  const year = options.year ?? true;
  return formatInZone(
    date,
    mode === "beijing" ? BeijingZone : "",
    seconds,
    year,
  );
}

// beijingTime is the same time in Beijing (for the tooltip when the device
// shows another zone).
export function beijingTime(value: string | null | undefined): string {
  const date = parseServerTime(value);
  if (!date) return "";
  return formatInZone(date, BeijingZone, true, true);
}

// reportZone is the zone the admin dashboard counts its days in (19.90):
// the device's, or Beijing's when the settings say so.
export function reportZone(mode: TimeZoneMode): string {
  return mode === "beijing" ? BeijingZone : deviceZone() || BeijingZone;
}

export const timeZoneSelector = (state: RootState): TimeZoneMode =>
  (state.settings.time_zone as TimeZoneMode) || "device";

// useServerTime gives serverTime bound to the chosen zone, and whether the
// shown times differ from Beijing time (to say so).
export function useServerTime() {
  const mode = useSelector(timeZoneSelector);
  const converted = mode === "device" && !deviceIsBeijing();
  const format = (value: string | null | undefined, options?: FormatOptions) =>
    serverTime(value, mode, options);
  return { format, mode, converted };
}
