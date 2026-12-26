import { describe, expect, it } from 'vitest';
import { trendTickFormatter } from '../../lib/chartData';

describe('trendTickFormatter', () => {
  it('uses the time of day when multiple scans share one calendar date', () => {
    const format = trendTickFormatter(['2026-07-19T09:20:00Z', '2026-07-19T18:54:00Z']);
    const morning = format('2026-07-19T09:20:00Z');
    const evening = format('2026-07-19T18:54:00Z');
    expect(morning).not.toBe(evening);
    expect(morning).not.toBe(format('2026-07-20T09:20:00Z'));
  });
});
