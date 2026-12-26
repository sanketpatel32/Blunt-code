import type { Scan } from '../types';

export const DAY_MS = 86_400_000;
export type HistoryBand = 'Today' | 'Yesterday' | 'This week' | 'Earlier';
const bandOrder: HistoryBand[] = ['Today', 'Yesterday', 'This week', 'Earlier'];

function startOfDay(time: number) {
  const day = new Date(time);
  day.setHours(0, 0, 0, 0);
  return day.getTime();
}

function bandOf(scan: Scan, todayStart: number, now: number): HistoryBand {
  const time = new Date(scan.finished_at ?? scan.started_at ?? '').getTime();
  if (Number.isNaN(time)) return 'Earlier';
  const day = startOfDay(time);
  if (day >= todayStart) return 'Today';
  if (day === todayStart - DAY_MS) return 'Yesterday';
  if (now - time < 7 * DAY_MS) return 'This week';
  return 'Earlier';
}

/** Buckets scans by recency of finished_at ?? started_at; missing or unparseable stamps land in Earlier. Only non-empty bands are returned, in chronological order. */
export function historyDateBands(scans: Scan[], now = Date.now()): Array<{ band: HistoryBand; scans: Scan[] }> {
  const todayStart = startOfDay(now);
  const grouped: Record<HistoryBand, Scan[]> = { Today: [], Yesterday: [], 'This week': [], Earlier: [] };
  for (const scan of scans) grouped[bandOf(scan, todayStart, now)].push(scan);
  return bandOrder.filter((band) => grouped[band].length > 0).map((band) => ({ band, scans: grouped[band] }));
}

/** Local-day-bounds date match shared by HistoryPage's all-page filtering and
 *  HistoryTable. The date inputs are parsed as LOCAL day bounds
 *  (`new Date('2026-09-06')` alone reads as UTC midnight, so UTC+ users lost
 *  the 00:00-05:30 window). Scans with unparseable dates only match an unset
 *  filter. */
export function scanMatchesDateRange(scan: Scan, dateFrom?: string, dateTo?: string): boolean {
  if (!dateFrom && !dateTo) return true;
  const t = new Date(scan.finished_at ?? scan.started_at ?? '').getTime();
  if (Number.isNaN(t)) return false;
  if (dateFrom && t < new Date(`${dateFrom}T00:00`).getTime()) return false;
  if (dateTo && t > new Date(`${dateTo}T23:59:59.999`).getTime()) return false;
  return true;
}
