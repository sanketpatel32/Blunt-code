import * as React from 'react';
import { Slot } from '@radix-ui/react-slot';
import { cva, type VariantProps } from 'class-variance-authority';
import { cn } from '../../lib/utils';

const buttonVariants = cva(
  'ui-action inline-flex items-center justify-center gap-1.5 whitespace-nowrap rounded-[var(--radius-button)] text-sm font-medium ring-offset-background transition-colors duration-150 ease-out focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--color-focus)] focus-visible:ring-offset-2 disabled:pointer-events-none disabled:opacity-50 [&_svg]:pointer-events-none [&_svg]:size-4 [&_svg]:shrink-0',
  {
    variants: {
      variant: {

        default: 'bg-[var(--color-accent)] text-[var(--color-accent-ink)] hover:bg-[var(--color-accent-hover)] disabled:opacity-100 disabled:bg-[var(--color-surface)] disabled:text-[var(--color-ink-faint)] disabled:border disabled:border-[var(--color-rule)] disabled:shadow-none',
        destructive: 'bg-[var(--color-danger)] text-[var(--color-danger-ink)] hover:bg-[var(--color-danger)]/90 shadow-sm disabled:opacity-100 disabled:bg-[var(--color-surface)] disabled:text-[var(--color-ink-faint)] disabled:border disabled:border-[var(--color-rule)] disabled:shadow-none',
        outline: 'border border-[var(--color-rule)] bg-[var(--color-surface)] text-[var(--color-ink)] hover:bg-[var(--color-surface-muted)] hover:border-[var(--color-rule-strong)]',
        secondary: 'border border-transparent bg-[var(--color-surface-muted)] text-[var(--color-ink)] hover:bg-[var(--color-surface-muted)] hover:border-[var(--color-rule-strong)]',
        ghost: 'hover:bg-[var(--color-surface-subtle)] hover:text-[var(--color-ink)] text-[var(--color-ink-soft)]',
        link: 'text-[var(--color-accent-strong)] underline-offset-4 hover:underline shadow-none',
      },
      size: {
        default: 'h-9 px-3.5 py-1.5',
        sm: 'h-8 rounded-[var(--radius-button)] px-2.5 text-[13px]',
        lg: 'h-10 px-4 text-sm',
        icon: 'h-9 w-9 rounded-[var(--radius-button)]',
      },
    },
    defaultVariants: { variant: 'default', size: 'default' },
  },
);

export interface ButtonProps extends React.ButtonHTMLAttributes<HTMLButtonElement>, VariantProps<typeof buttonVariants> {
  asChild?: boolean;
}

const Button = React.forwardRef<HTMLButtonElement, ButtonProps>(({ className, variant, size, asChild = false, ...props }, ref) => {
  const Comp = asChild ? Slot : 'button';
  return <Comp className={cn(buttonVariants({ variant, size, className }))} ref={ref} {...props} />;
});
Button.displayName = 'Button';
export { Button, buttonVariants };
