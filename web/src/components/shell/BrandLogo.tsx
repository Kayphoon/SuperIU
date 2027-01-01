import * as React from 'react';

/**
 * SuperIU brand mark: a compact geometric "S" in a warm charcoal rounded tile.
 * Inline SVG so it inherits the warm oat / charcoal theme tokens and stays
 * crisp at sidebar (26px) and empty-state (38px) sizes.
 */
export function BrandLogo({
  size = 26,
  className,
}: {
  size?: number;
  className?: string;
}) {
  return (
    <span
      className={className ? `siu-brand-logo ${className}` : 'siu-brand-logo'}
      style={{ width: size, height: size }}
      aria-hidden="true"
    >
      <svg viewBox="0 0 24 24" fill="none" focusable="false">
        <path
          d="M16.8 7.4C15.6 5.8 13.9 4.9 11.8 4.9C8.9 4.9 6.9 6.3 6.9 8.5C6.9 10.7 8.7 11.7 11.8 12.4C14.9 13.1 16.9 14.1 16.9 16.5C16.9 18.8 14.9 20.3 12 20.3C9.5 20.3 7.6 19.5 6.3 18"
          stroke="currentColor"
          strokeWidth="2.5"
          strokeLinecap="round"
          strokeLinejoin="round"
        />
      </svg>
    </span>
  );
}

export default BrandLogo;
