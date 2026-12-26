import type { ComponentProps } from 'react';
import { LoaderCircle } from 'lucide-react';

type ButtonProps = ComponentProps<'button'> & {
  variant?: 'primary' | 'plain' | 'normal';
  loading?: boolean;
};

export function Button({ className, variant = 'normal', children, disabled, loading, ...props }: ButtonProps) {
  return (
    <button
      type="button"
      {...props}
      className={['control', variant, className].filter(Boolean).join(' ')}
      disabled={disabled || loading}
      aria-busy={loading || undefined}
    >
      {children}
      {loading && <LoaderCircle className="spin" aria-hidden />}
    </button>
  );
}
