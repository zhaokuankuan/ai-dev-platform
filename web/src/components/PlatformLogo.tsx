import React from 'react';

export interface PlatformLogoPreset {
  key: string;
  name: string;
  tagline: string;
  svg: string;
}

export const PLATFORM_LOGO_PRESETS: PlatformLogoPreset[] = [
  {
    key: 'preset:orbit',
    name: '星轨智核',
    tagline: '默认 · 靛蓝星环',
    svg: `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" fill="none">
      <defs>
        <linearGradient id="g-orbit" x1="4" y1="4" x2="60" y2="60" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stop-color="#4F46E5"/>
          <stop offset="52%" stop-color="#6366F1"/>
          <stop offset="100%" stop-color="#06B6D4"/>
        </linearGradient>
        <linearGradient id="g-orbit-r" x1="12" y1="48" x2="52" y2="16" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stop-color="#A5F3FC" stop-opacity="0.95"/>
          <stop offset="100%" stop-color="#FFFFFF" stop-opacity="0.5"/>
        </linearGradient>
      </defs>
      <rect x="2" y="2" width="60" height="60" rx="16" fill="url(#g-orbit)"/>
      <rect x="3" y="3" width="58" height="58" rx="15" stroke="#FFFFFF" stroke-opacity="0.22" stroke-width="1.5"/>
      <ellipse cx="32" cy="32" rx="21" ry="9.5" transform="rotate(-28 32 32)" stroke="url(#g-orbit-r)" stroke-width="2.6"/>
      <path d="M32 14L35.4 26.6L48 30L35.4 33.4L32 46L28.6 33.4L16 30L28.6 26.6L32 14Z" fill="#FFFFFF"/>
      <circle cx="48" cy="20" r="3.2" fill="#A5F3FC"/>
    </svg>`,
  },
  {
    key: 'preset:spark',
    name: '双子星辉',
    tagline: '电光紫 · 灵感脉冲',
    svg: `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" fill="none">
      <defs>
        <linearGradient id="g-spark" x1="4" y1="4" x2="60" y2="60" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stop-color="#7C3AED"/>
          <stop offset="55%" stop-color="#A855F7"/>
          <stop offset="100%" stop-color="#EC4899"/>
        </linearGradient>
      </defs>
      <rect x="2" y="2" width="60" height="60" rx="16" fill="url(#g-spark)"/>
      <rect x="3" y="3" width="58" height="58" rx="15" stroke="#FFFFFF" stroke-opacity="0.22" stroke-width="1.5"/>
      <path d="M27 13L31 27L45 31L31 35L27 49L23 35L9 31L23 27L27 13Z" fill="#FFFFFF"/>
      <path d="M46 14L48.2 21.8L56 24L48.2 26.2L46 34L43.8 26.2L36 24L43.8 21.8L46 14Z" fill="#FDE68A"/>
      <circle cx="46" cy="46" r="3" fill="#FFFFFF" fill-opacity="0.8"/>
    </svg>`,
  },
  {
    key: 'preset:cube',
    name: '智算魔方',
    tagline: '钴蓝 · 立体架构',
    svg: `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" fill="none">
      <defs>
        <linearGradient id="g-cube" x1="4" y1="4" x2="60" y2="60" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stop-color="#1D4ED8"/>
          <stop offset="55%" stop-color="#2563EB"/>
          <stop offset="100%" stop-color="#38BDF8"/>
        </linearGradient>
      </defs>
      <rect x="2" y="2" width="60" height="60" rx="16" fill="url(#g-cube)"/>
      <rect x="3" y="3" width="58" height="58" rx="15" stroke="#FFFFFF" stroke-opacity="0.22" stroke-width="1.5"/>
      <path d="M32 13L49 22.5V41.5L32 51L15 41.5V22.5L32 13Z" stroke="#FFFFFF" stroke-width="2.6" stroke-linejoin="round"/>
      <path d="M32 13L49 22.5L32 32L15 22.5L32 13Z" fill="#FFFFFF" fill-opacity="0.28"/>
      <path d="M32 32V51" stroke="#FFFFFF" stroke-width="2.6" stroke-linecap="round"/>
      <path d="M32 32L49 22.5" stroke="#BAE6FD" stroke-width="2.2"/>
      <path d="M32 32L15 22.5" stroke="#BAE6FD" stroke-width="2.2"/>
      <circle cx="32" cy="32" r="3.5" fill="#FFFFFF"/>
    </svg>`,
  },
  {
    key: 'preset:bolt',
    name: '极速引擎',
    tagline: '翠青 · 自动化交付',
    svg: `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" fill="none">
      <defs>
        <linearGradient id="g-bolt" x1="4" y1="4" x2="60" y2="60" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stop-color="#059669"/>
          <stop offset="55%" stop-color="#0D9488"/>
          <stop offset="100%" stop-color="#0EA5E9"/>
        </linearGradient>
      </defs>
      <rect x="2" y="2" width="60" height="60" rx="16" fill="url(#g-bolt)"/>
      <rect x="3" y="3" width="58" height="58" rx="15" stroke="#FFFFFF" stroke-opacity="0.22" stroke-width="1.5"/>
      <path d="M36 12L17 35H31L27 52L47 28H33L36 12Z" fill="#FFFFFF" stroke="#FFFFFF" stroke-width="1.5" stroke-linejoin="round"/>
    </svg>`,
  },
  {
    key: 'preset:terminal',
    name: '极客终端',
    tagline: '暗夜石墨 · 代码中枢',
    svg: `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" fill="none">
      <defs>
        <linearGradient id="g-term" x1="4" y1="4" x2="60" y2="60" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stop-color="#0F172A"/>
          <stop offset="60%" stop-color="#1E293B"/>
          <stop offset="100%" stop-color="#0F766E"/>
        </linearGradient>
      </defs>
      <rect x="2" y="2" width="60" height="60" rx="16" fill="url(#g-term)"/>
      <rect x="3" y="3" width="58" height="58" rx="15" stroke="#38BDF8" stroke-opacity="0.35" stroke-width="1.5"/>
      <path d="M18 22L29 32L18 42" stroke="#38BDF8" stroke-width="4" stroke-linecap="round" stroke-linejoin="round"/>
      <path d="M33 42H47" stroke="#A5F3FC" stroke-width="4" stroke-linecap="round"/>
      <circle cx="47" cy="21" r="3" fill="#34D399"/>
    </svg>`,
  },
  {
    key: 'preset:prism',
    name: '棱镜智造',
    tagline: '深邃蓝金 · 秩序之光',
    svg: `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" fill="none">
      <defs>
        <linearGradient id="g-prism" x1="4" y1="4" x2="60" y2="60" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stop-color="#1E3A8A"/>
          <stop offset="55%" stop-color="#4338CA"/>
          <stop offset="100%" stop-color="#F59E0B"/>
        </linearGradient>
      </defs>
      <rect x="2" y="2" width="60" height="60" rx="16" fill="url(#g-prism)"/>
      <rect x="3" y="3" width="58" height="58" rx="15" stroke="#FFFFFF" stroke-opacity="0.22" stroke-width="1.5"/>
      <path d="M32 13L51 47H13L32 13Z" fill="#FFFFFF" fill-opacity="0.16" stroke="#FFFFFF" stroke-width="2.6" stroke-linejoin="round"/>
      <path d="M32 13L32 47" stroke="#FDE68A" stroke-width="2.2"/>
      <path d="M32 33L51 47" stroke="#FFFFFF" stroke-opacity="0.65" stroke-width="2"/>
      <path d="M32 33L13 47" stroke="#FFFFFF" stroke-opacity="0.65" stroke-width="2"/>
    </svg>`,
  },
  {
    key: 'preset:shield',
    name: '磐石守护',
    tagline: '深海碧玉 · 质量门禁',
    svg: `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" fill="none">
      <defs>
        <linearGradient id="g-shield" x1="4" y1="4" x2="60" y2="60" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stop-color="#0369A1"/>
          <stop offset="55%" stop-color="#0284C7"/>
          <stop offset="100%" stop-color="#10B981"/>
        </linearGradient>
      </defs>
      <rect x="2" y="2" width="60" height="60" rx="16" fill="url(#g-shield)"/>
      <rect x="3" y="3" width="58" height="58" rx="15" stroke="#FFFFFF" stroke-opacity="0.22" stroke-width="1.5"/>
      <path d="M32 12L49 19V32C49 42.2 41.7 49.4 32 53C22.3 49.4 15 42.2 15 32V19L32 12Z" fill="#FFFFFF" fill-opacity="0.18" stroke="#FFFFFF" stroke-width="2.5" stroke-linejoin="round"/>
      <path d="M24.5 32.5L29.8 37.8L40.5 26.5" stroke="#FFFFFF" stroke-width="3.6" stroke-linecap="round" stroke-linejoin="round"/>
    </svg>`,
  },
  {
    key: 'preset:rocket',
    name: '跃迁交付',
    tagline: '烈焰珊瑚 · 敏捷冲刺',
    svg: `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" fill="none">
      <defs>
        <linearGradient id="g-rocket" x1="4" y1="4" x2="60" y2="60" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stop-color="#EA580C"/>
          <stop offset="50%" stop-color="#E11D48"/>
          <stop offset="100%" stop-color="#7C3AED"/>
        </linearGradient>
      </defs>
      <rect x="2" y="2" width="60" height="60" rx="16" fill="url(#g-rocket)"/>
      <rect x="3" y="3" width="58" height="58" rx="15" stroke="#FFFFFF" stroke-opacity="0.22" stroke-width="1.5"/>
      <path d="M44 16C34 17 25.5 24 22 34L30 42C40 38.5 47 30 48 20L44 16Z" fill="#FFFFFF"/>
      <circle cx="36.5" cy="27.5" r="3.5" fill="#E11D48"/>
      <path d="M22 34L14 36L20 42" fill="#FDE68A"/>
      <path d="M30 42L28 50L22 44" fill="#FDE68A"/>
      <path d="M16 48L22 42" stroke="#FFFFFF" stroke-width="2.6" stroke-linecap="round"/>
    </svg>`,
  },
];

export function logoToDataURI(logo?: string): string {
  const raw = (logo || '').trim();
  if (raw.startsWith('data:image/') || raw.startsWith('http://') || raw.startsWith('https://') || raw.startsWith('/')) {
    return raw;
  }
  const preset = PLATFORM_LOGO_PRESETS.find((p) => p.key === raw) || PLATFORM_LOGO_PRESETS[0];
  return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(preset.svg)}`;
}

export function applyBrandToDocument(brand: { platform_name?: string; logo?: string }) {
  if (brand.platform_name) {
    document.title = brand.platform_name;
  }
  const href = logoToDataURI(brand.logo);
  let link = document.querySelector<HTMLLinkElement>('link[rel="icon"]');
  if (!link) {
    link = document.createElement('link');
    link.rel = 'icon';
    document.head.appendChild(link);
  }
  link.type = href.startsWith('data:image/svg+xml') ? 'image/svg+xml' : 'image/png';
  link.href = href;
}

interface PlatformLogoProps {
  logo?: string;
  size?: number;
  radius?: number;
  style?: React.CSSProperties;
}

export const PlatformLogo: React.FC<PlatformLogoProps> = ({ logo, size = 34, radius = 9, style }) => {
  const src = logoToDataURI(logo);
  const isCustom =
    !!logo &&
    (logo.startsWith('data:image/') || logo.startsWith('http://') || logo.startsWith('https://') || logo.startsWith('/'));

  return (
    <div
      style={{
        width: size,
        height: size,
        borderRadius: radius,
        overflow: 'hidden',
        flexShrink: 0,
        display: 'inline-flex',
        alignItems: 'center',
        justifyContent: 'center',
        boxShadow: '0 4px 12px rgba(79, 70, 229, 0.28)',
        background: isCustom ? 'var(--semi-color-fill-0)' : 'transparent',
        ...style,
      }}
    >
      <img
        src={src}
        alt="Platform Logo"
        style={{
          width: '100%',
          height: '100%',
          objectFit: isCustom ? 'cover' : 'contain',
          display: 'block',
        }}
      />
    </div>
  );
};
