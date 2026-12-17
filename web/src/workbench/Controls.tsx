// Adapted from the coss ui button and switch registry. MIT, see public/coss-license.txt.
// The app supplies its own CSS and uses Lucide for the loading indicator.

import { mergeProps } from '@base-ui/react/merge-props';
import { useRender } from '@base-ui/react/use-render';
import { cva, type VariantProps } from 'class-variance-authority';
import type * as React from 'react';
import { LoaderCircle as Spinner } from 'lucide-react';
const buttonVariants = cva('control', {
  variants: {
    variant: { primary: 'primary', plain: 'plain', normal: 'normal' },
    size: { small: 'compact', default: '' },
  },
  defaultVariants: { variant: 'normal' },
});
export interface ButtonProps extends useRender.ComponentProps<'button'> {
  variant?: VariantProps<typeof buttonVariants>['variant'];
  size?: VariantProps<typeof buttonVariants>['size'];
  loading?: boolean;
}

export function Button({
  className,
  variant,
  size,
  render,
  children,
  loading = false,
  disabled: disabledProp,
  ...props
}: ButtonProps): React.ReactElement {
  const isDisabled: boolean = Boolean(loading || disabledProp);
  const typeValue: React.ButtonHTMLAttributes<HTMLButtonElement>['type'] = render ? undefined : 'button';

  const defaultProps = {
    children: (
      <>
        {children}
        {loading && <Spinner className="spin" data-slot="button-loading-indicator" />}
      </>
    ),
    className: buttonVariants({ className, size, variant }),
    'aria-disabled': loading || undefined,
    'data-loading': loading ? '' : undefined,
    'data-slot': 'button',
    disabled: isDisabled,
    type: typeValue,
  };

  return useRender({
    defaultTagName: 'button',
    props: mergeProps<'button'>(defaultProps, props),
    render,
  });
}
import { Switch as SwitchPrimitive } from '@base-ui/react/switch';
export function Switch({ className, ...props }: SwitchPrimitive.Root.Props): React.ReactElement {
  return (
    <SwitchPrimitive.Root className={className} data-slot="switch" {...props}>
      <SwitchPrimitive.Thumb data-slot="switch-thumb" />
    </SwitchPrimitive.Root>
  );
}
