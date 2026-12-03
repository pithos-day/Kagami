/** Kagami のアイコン（public/favicon.svg と同じ形）。色は文字色に合わせる */
export const AppIcon = ({ className }: { className?: string }) => (
  <svg viewBox="0 0 32 32" className={className} fill="currentColor" aria-hidden="true">
    <path d="M4 8a4 4 0 0 1 4-4h16a4 4 0 0 1 4 4v8H4z" />
    <rect x="4" y="18" width="24" height="3" rx="1.5" />
    <rect x="4" y="23" width="18" height="2" rx="1" opacity="0.8" />
    <rect x="10" y="27" width="18" height="2" rx="1" opacity="0.55" />
  </svg>
);
