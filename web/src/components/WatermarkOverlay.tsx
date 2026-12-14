import React, { useMemo } from 'react';
import { useAuthStore } from '../stores/authStore';

export const WatermarkOverlay: React.FC = () => {
  const { user, brand, platformName } = useAuthStore();

  const bgImage = useMemo(() => {
    if (!brand?.watermark_enabled || !user) return '';
    const today = new Date().toISOString().slice(0, 10);
    const label = `${user.nickname || user.username} (${user.username}) · ${platformName} · ${today}`;
    const safe = label.replace(/[&<>"']/g, '');
    const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="320" height="190" viewBox="0 0 320 190">
      <text x="160" y="95" fill="rgba(128,140,160,0.11)" font-size="13" font-family="Inter, PingFang SC, Microsoft YaHei, sans-serif" text-anchor="middle" transform="rotate(-24 160 95)">${safe}</text>
    </svg>`;
    return `url("data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}")`;
  }, [brand?.watermark_enabled, user, platformName]);

  if (!bgImage) return null;

  return (
    <div
      aria-hidden="true"
      className="app-watermark-overlay"
      style={{
        position: 'fixed',
        inset: 0,
        zIndex: 9999,
        pointerEvents: 'none',
        backgroundImage: bgImage,
        backgroundRepeat: 'repeat',
      }}
    />
  );
};
