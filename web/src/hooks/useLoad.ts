import { useCallback, useEffect, useRef, useState } from 'react';
import { message } from '../lib/notice';

type Snapshot<T> = { key: object; data?: T; error?: string; loading: boolean };

/**
 * Load `load()` whenever `deps` change. Results are stamped with the deps
 * generation that produced them, so the moment deps change the hook reports
 * `data: undefined, loading: true` instead of the previous key's data under
 * the new key. A manual `reload()` keeps the current data on screen while it
 * refreshes. Each run gets an AbortSignal that is aborted when deps change, a
 * newer run starts, or the component unmounts; aborted/stale runs never touch
 * state.
 */
export function useLoad<T>(load: (signal: AbortSignal) => Promise<T>, deps: unknown[]) {
  // A generation owns its loader, cancellation and result. Compare the caller's
  // inputs by React's Object.is semantics, including object and undefined keys.
  const [key, setKey] = useState(() => ({ deps, load }));
  const changed = key.deps.length !== deps.length || deps.some((v, i) => !Object.is(v, key.deps[i]));
  if (changed) setKey({ deps, load });

  const [snapshot, setSnapshot] = useState<Snapshot<T>>(() => ({ key, loading: true }));
  const controller = useRef<AbortController | null>(null);
  const reload = useCallback(async () => {
    controller.current?.abort();
    const ctrl = new AbortController();
    controller.current = ctrl;
    setSnapshot(s => s.key !== key ? { key, loading: true } : s.loading ? s : { ...s, error: undefined, loading: true });
    try {
      const data = await key.load(ctrl.signal);
      if (!ctrl.signal.aborted) setSnapshot({ key, data, loading: false });
    } catch (e) {
      if (!ctrl.signal.aborted) {
        setSnapshot(s => ({ key, data: s.key === key ? s.data : undefined, error: message(e), loading: false }));
      }
    } finally {
      if (controller.current === ctrl) controller.current = null;
    }
  }, [key]);

  useEffect(() => {
    void reload();
    return () => controller.current?.abort();
  }, [reload]);
  const current: Snapshot<T> = !changed && snapshot.key === key ? snapshot : { key, loading: true };
  return { data: current.data, error: current.error, loading: current.loading, reload };
}
