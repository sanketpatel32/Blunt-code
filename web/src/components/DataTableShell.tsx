import * as React from 'react';
import type { ReactNode } from 'react';
import { cn } from '../lib/utils';

export type DataTableShellProps = {
  children: ReactNode;
  className?: string;
  stickyFirstColumn?: boolean;
  minWidth?: string;
  /** Accessible name for the horizontal scroll region. Keyboard users need
   *  the wrapper itself in the tab order so Shift+wheel is not the only way
   *  to reach off-screen columns. */
  label?: string;
};

export const DataTableShell = React.forwardRef<HTMLDivElement, DataTableShellProps>(function DataTableShell(
  { children, className, stickyFirstColumn = false, label = 'Data table' },
  ref,
) {
  return (
    <div
      ref={ref}
      role="region"
      aria-label={label}
      tabIndex={0}
      className={cn(
        'table-wrap relative',
        stickyFirstColumn && 'data-table-sticky-first',
        className,
      )}
      data-sticky-first={stickyFirstColumn ? '' : undefined}
    >
      {children}
    </div>
  );
});
