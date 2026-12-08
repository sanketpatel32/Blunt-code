import { useCallback, useEffect, useRef, useState } from 'react';
import { api } from '../../api';
import { message } from '../../lib/notice';
import type { Finding, FindingPage, FindingsQuery } from '../../types';

type RowsState = {
  /** Sparse row cache keyed by absolute index in the current filtered/sorted result set. */
  rows: Record<number, Finding>;
  total: number;
  statusCounts?: FindingPage['status_counts'];
  facets?: FindingPage['facets'];
  initialLoading: boolean;
  initialError?: string;
  loadingPages: Record<number, true>;
  pageErrors: Record<number, string>;
};

const emptyRowsState = (): RowsState => ({ rows: {}, total: 0, initialLoading: true, loadingPages: {}, pageErrors: {} });

/**
 * Sparse infinite-loader cache for the report findings table.
 *
 * The virtualized table owns every row POSITION in the filtered result set;
 * this hook owns only the windows the viewport has actually needed. A row's
 * absolute index maps to `page = floor(index / pageSize) + 1`, each page is
 * requested at most once per query generation, and filter/sort/search changes
 * abort the old generation before page one of the new one starts. That is the
 * piece the append-only "Show more" model could not express: rows are fetched
 * because they are near the viewport, not because the user manually accumulated
 * a contiguous prefix.
 */
export function usePagedFindings(scanId: string, baseParams: FindingsQuery, pageSize: number) {
  const [state, setState] = useState<RowsState>(emptyRowsState);
  const generationRef = useRef(0);
  const controllersRef = useRef(new Map<number, AbortController>());
  const requestedPagesRef = useRef(new Set<number>());
  const loadedPagesRef = useRef(new Set<number>());
  const totalRef = useRef(0);
  const baseParamsRef = useRef(baseParams);
  baseParamsRef.current = baseParams;

  const loadPage = useCallback(async (page: number, generation = generationRef.current, force = false) => {
    if (page < 1) return;
    if (!force && (requestedPagesRef.current.has(page) || loadedPagesRef.current.has(page))) return;
    if (force && requestedPagesRef.current.has(page)) {
      // A mutation-triggered refresh must not reuse an in-flight response that
      // may have been read before the mutation committed.
      controllersRef.current.get(page)?.abort();
      controllersRef.current.delete(page);
      requestedPagesRef.current.delete(page);
    } else if (requestedPagesRef.current.has(page)) {
      return;
    }
    requestedPagesRef.current.add(page);
    const controller = new AbortController();
    controllersRef.current.set(page, controller);
    setState((current) => ({
      ...current,
      initialLoading: page === 1 ? true : current.initialLoading,
      initialError: page === 1 ? undefined : current.initialError,
      loadingPages: { ...current.loadingPages, [page]: true },
      pageErrors: Object.fromEntries(Object.entries(current.pageErrors).filter(([key]) => Number(key) !== page)),
    }));
    try {
      const data = await api.findings(scanId, { ...baseParamsRef.current, page: String(page), page_size: String(pageSize) }, { signal: controller.signal });
      if (generation !== generationRef.current) return;
      loadedPagesRef.current.add(page);
      totalRef.current = data.total ?? 0;
      setState((current) => {
        const rows = { ...current.rows };
        const offset = (page - 1) * pageSize;
        (data.items ?? []).forEach((finding, itemIndex) => {
          rows[offset + itemIndex] = finding;
        });
        // A forced refresh can return a shorter page after data shrank; clear
        // the stale tail of that window instead of retaining ghost rows.
        for (let itemIndex = (data.items ?? []).length; itemIndex < pageSize; itemIndex += 1) delete rows[offset + itemIndex];
        const loadingPages = { ...current.loadingPages };
        delete loadingPages[page];
        return {
          ...current,
          rows,
          total: data.total ?? 0,
          statusCounts: page === 1 ? data.status_counts ?? current.statusCounts : current.statusCounts,
          facets: page === 1 ? data.facets ?? current.facets : current.facets,
          initialLoading: page === 1 ? false : current.initialLoading,
          initialError: page === 1 ? undefined : current.initialError,
          loadingPages,
        };
      });
    } catch (error) {
      if (controller.signal.aborted || generation !== generationRef.current) return;
      totalRef.current = page === 1 ? 0 : totalRef.current;
      setState((current) => {
        const loadingPages = { ...current.loadingPages };
        delete loadingPages[page];
        return {
          ...current,
          total: page === 1 ? 0 : current.total,
          initialLoading: page === 1 ? false : current.initialLoading,
          initialError: page === 1 ? message(error) : current.initialError,
          loadingPages,
          pageErrors: page === 1 ? current.pageErrors : { ...current.pageErrors, [page]: message(error) },
        };
      });
    } finally {
      if (controllersRef.current.get(page) === controller) {
        controllersRef.current.delete(page);
        requestedPagesRef.current.delete(page);
      }
    }
  }, [scanId, pageSize]);

  const queryKey = `${scanId}\n${pageSize}\n${JSON.stringify(baseParams)}`;
  useEffect(() => {
    const generation = ++generationRef.current;
    for (const controller of controllersRef.current.values()) controller.abort();
    controllersRef.current.clear();
    requestedPagesRef.current = new Set();
    loadedPagesRef.current = new Set();
    totalRef.current = 0;
    setState(emptyRowsState());
    void loadPage(1, generation, true);
    return () => {
      for (const controller of controllersRef.current.values()) controller.abort();
      controllersRef.current.clear();
    };
  }, [queryKey, loadPage]);

  /** Ensure the window containing an absolute row index is in flight or loaded. */
  const ensureIndex = useCallback((index: number) => {
    if (index < 0) return;
    if (totalRef.current > 0 && index >= totalRef.current) return;
    const page = Math.floor(index / pageSize) + 1;
    void loadPage(page);
  }, [loadPage, pageSize]);

  /** Refetch every window currently in the sparse cache after a mutation flipped row status/counts. */
  const reloadLoadedPages = useCallback(async () => {
    const pages = [...loadedPagesRef.current].sort((a, b) => a - b);
    if (!pages.length) {
      await loadPage(1, generationRef.current, true);
      return;
    }
    await Promise.all(pages.map((page) => loadPage(page, generationRef.current, true)));
  }, [loadPage]);

  const retryPage = useCallback((page: number) => {
    void loadPage(page, generationRef.current, true);
  }, [loadPage]);

  const loadedCount = Object.keys(state.rows).length;
  const loading = Object.keys(state.loadingPages).length > 0;
  return {
    rows: state.rows,
    total: state.total,
    loadedCount,
    statusCounts: state.statusCounts,
    facets: state.facets,
    initialLoading: state.initialLoading,
    initialError: state.initialError,
    loading,
    pageErrors: state.pageErrors,
    ensureIndex,
    retryPage,
    reloadLoadedPages,
  };
}

export type PagedFindings = ReturnType<typeof usePagedFindings>;
