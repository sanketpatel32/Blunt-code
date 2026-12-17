import * as React from 'react';


export interface PageHeaderProps {
  title: React.ReactNode;
  badge?: React.ReactNode;
  meta?: React.ReactNode;
  actions?: React.ReactNode;
  className?: string;
  children?: React.ReactNode;
}

export function PageHeader({ title, badge, meta, actions, className = '', children }: PageHeaderProps) {
  return <header className={['page-heading page-header', className].join(' ')}>
    <h1 className="page-title">{title}</h1>
    {badge && <div className="page-heading-badge">{badge}</div>}
    {meta && <div className="page-heading-meta">{meta}</div>}
    {children}
    {actions && <div className="page-heading-actions">{actions}</div>}
  </header>;
}
