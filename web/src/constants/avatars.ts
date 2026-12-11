export interface PresetAvatar {
  id: string;
  key: string; // stored as "preset:<id>"
  label: string;
  src: string;
}

function svgDataUri(svg: string): string {
  return `data:image/svg+xml;utf8,${encodeURIComponent(svg.trim())}`;
}

export const PRESET_AVATARS: PresetAvatar[] = [
  {
    id: 'coder',
    key: 'preset:coder',
    label: '极客码农',
    src: svgDataUri(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 80 80">
      <defs><linearGradient id="g1" x1="0" y1="0" x2="1" y2="1"><stop offset="0%" stop-color="#2563eb"/><stop offset="100%" stop-color="#06b6d4"/></linearGradient></defs>
      <rect width="80" height="80" rx="40" fill="url(#g1)"/>
      <circle cx="40" cy="34" r="14" fill="#fde68a"/>
      <path d="M26 30c2-11 26-11 28 0-4-4-24-4-28 0z" fill="#1e293b"/>
      <rect x="29" y="31" width="9" height="6" rx="2" fill="none" stroke="#0f172a" stroke-width="2"/>
      <rect x="42" y="31" width="9" height="6" rx="2" fill="none" stroke="#0f172a" stroke-width="2"/>
      <line x1="38" y1="34" x2="42" y2="34" stroke="#0f172a" stroke-width="2"/>
      <path d="M35 42q5 4 10 0" fill="none" stroke="#92400e" stroke-width="2" stroke-linecap="round"/>
      <path d="M18 72c2-14 12-20 22-20s20 6 22 20z" fill="#0f172a"/>
      <path d="M32 58l-4 4 4 4M48 58l4 4-4 4M42 56l-4 12" fill="none" stroke="#38bdf8" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"/>
    </svg>`),
  },
  {
    id: 'architect',
    key: 'preset:architect',
    label: '系统架构师',
    src: svgDataUri(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 80 80">
      <defs><linearGradient id="g2" x1="0" y1="0" x2="1" y2="1"><stop offset="0%" stop-color="#6366f1"/><stop offset="100%" stop-color="#8b5cf6"/></linearGradient></defs>
      <rect width="80" height="80" rx="40" fill="url(#g2)"/>
      <circle cx="40" cy="33" r="14" fill="#fed7aa"/>
      <path d="M25 32c1-13 29-14 30 0-3-7-27-7-30 0z" fill="#312e81"/>
      <circle cx="35" cy="34" r="2" fill="#1e1b4b"/><circle cx="45" cy="34" r="2" fill="#1e1b4b"/>
      <path d="M36 41q4 3 8 0" fill="none" stroke="#9a3412" stroke-width="2" stroke-linecap="round"/>
      <path d="M18 72c2-15 11-21 22-21s20 6 22 21z" fill="#1e1b4b"/>
      <polygon points="40,53 35,64 40,68 45,64" fill="#a5b4fc"/>
    </svg>`),
  },
  {
    id: 'ai-bot',
    key: 'preset:ai-bot',
    label: 'AI 智脑',
    src: svgDataUri(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 80 80">
      <defs><linearGradient id="g3" x1="0" y1="0" x2="1" y2="1"><stop offset="0%" stop-color="#0ea5e9"/><stop offset="100%" stop-color="#14b8a6"/></linearGradient></defs>
      <rect width="80" height="80" rx="40" fill="url(#g3)"/>
      <line x1="40" y1="14" x2="40" y2="23" stroke="#e0f2fe" stroke-width="3" stroke-linecap="round"/>
      <circle cx="40" cy="13" r="3.5" fill="#fef08a"/>
      <rect x="20" y="23" width="40" height="32" rx="11" fill="#0f172a"/>
      <rect x="25" y="29" width="30" height="16" rx="6" fill="#1e293b"/>
      <circle cx="33" cy="37" r="4" fill="#38bdf8"/><circle cx="47" cy="37" r="4" fill="#38bdf8"/>
      <rect x="33" y="49" width="14" height="2.8" rx="1.4" fill="#2dd4bf"/>
      <path d="M24 72c2-10 8-14 16-14s14 4 16 14z" fill="#e0f2fe"/>
    </svg>`),
  },
  {
    id: 'astronaut',
    key: 'preset:astronaut',
    label: '领航宇航员',
    src: svgDataUri(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 80 80">
      <defs><linearGradient id="g4" x1="0" y1="0" x2="1" y2="1"><stop offset="0%" stop-color="#1e3a8a"/><stop offset="100%" stop-color="#3b82f6"/></linearGradient></defs>
      <rect width="80" height="80" rx="40" fill="url(#g4)"/>
      <circle cx="18" cy="20" r="1.6" fill="#fff"/><circle cx="62" cy="18" r="2" fill="#fde047"/><circle cx="66" cy="36" r="1.4" fill="#fff"/>
      <circle cx="40" cy="36" r="19" fill="#f8fafc"/>
      <rect x="25" y="26" width="30" height="19" rx="9" fill="#0f172a"/>
      <path d="M30 31q6-3 12 0" fill="none" stroke="#38bdf8" stroke-width="2.5" stroke-linecap="round" opacity="0.8"/>
      <path d="M18 72c3-13 11-18 22-18s19 5 22 18z" fill="#e2e8f0"/>
      <rect x="33" y="60" width="14" height="8" rx="2" fill="#2563eb"/>
    </svg>`),
  },
  {
    id: 'cat-dev',
    key: 'preset:cat-dev',
    label: '橘猫工程师',
    src: svgDataUri(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 80 80">
      <defs><linearGradient id="g5" x1="0" y1="0" x2="1" y2="1"><stop offset="0%" stop-color="#f97316"/><stop offset="100%" stop-color="#fbbf24"/></linearGradient></defs>
      <rect width="80" height="80" rx="40" fill="url(#g5)"/>
      <polygon points="22,34 26,16 37,26" fill="#ffedd5"/><polygon points="58,34 54,16 43,26" fill="#ffedd5"/>
      <polygon points="25,31 27,20 34,26" fill="#fb923c"/><polygon points="55,31 53,20 46,26" fill="#fb923c"/>
      <circle cx="40" cy="44" r="20" fill="#ffedd5"/>
      <circle cx="33" cy="42" r="2.8" fill="#1f2937"/><circle cx="47" cy="42" r="2.8" fill="#1f2937"/>
      <polygon points="40,46 37,49 43,49" fill="#f97316"/>
      <path d="M35 52q5 4 10 0" fill="none" stroke="#9a3412" stroke-width="2" stroke-linecap="round"/>
      <path d="M20 42h-6M20 47h-5M60 42h6M60 47h5" stroke="#c2410c" stroke-width="1.8" stroke-linecap="round"/>
    </svg>`),
  },
  {
    id: 'shiba',
    key: 'preset:shiba',
    label: '柴犬全栈',
    src: svgDataUri(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 80 80">
      <defs><linearGradient id="g6" x1="0" y1="0" x2="1" y2="1"><stop offset="0%" stop-color="#f59e0b"/><stop offset="100%" stop-color="#fcd34d"/></linearGradient></defs>
      <rect width="80" height="80" rx="40" fill="url(#g6)"/>
      <polygon points="20,36 24,17 36,28" fill="#d97706"/><polygon points="60,36 56,17 44,28" fill="#d97706"/>
      <circle cx="40" cy="45" r="20" fill="#d97706"/>
      <ellipse cx="40" cy="51" rx="15" ry="12" fill="#fef3c7"/>
      <circle cx="33" cy="40" r="2.5" fill="#1f2937"/><circle cx="47" cy="40" r="2.5" fill="#1f2937"/>
      <circle cx="32" cy="35" r="2" fill="#fef3c7"/><circle cx="48" cy="35" r="2" fill="#fef3c7"/>
      <ellipse cx="40" cy="47" rx="3.5" ry="2.5" fill="#1f2937"/>
      <path d="M35 53q5 4 10 0" fill="none" stroke="#78350f" stroke-width="2" stroke-linecap="round"/>
    </svg>`),
  },
  {
    id: 'panda',
    key: 'preset:panda',
    label: '熊猫测试官',
    src: svgDataUri(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 80 80">
      <defs><linearGradient id="g7" x1="0" y1="0" x2="1" y2="1"><stop offset="0%" stop-color="#10b981"/><stop offset="100%" stop-color="#34d399"/></linearGradient></defs>
      <rect width="80" height="80" rx="40" fill="url(#g7)"/>
      <circle cx="24" cy="24" r="8" fill="#111827"/><circle cx="56" cy="24" r="8" fill="#111827"/>
      <circle cx="40" cy="44" r="21" fill="#ffffff"/>
      <ellipse cx="32" cy="42" rx="6" ry="5" transform="rotate(-15 32 42)" fill="#111827"/>
      <ellipse cx="48" cy="42" rx="6" ry="5" transform="rotate(15 48 42)" fill="#111827"/>
      <circle cx="33" cy="41" r="2" fill="#fff"/><circle cx="47" cy="41" r="2" fill="#fff"/>
      <ellipse cx="40" cy="49" rx="3.5" ry="2.2" fill="#111827"/>
      <path d="M36 54q4 3 8 0" fill="none" stroke="#111827" stroke-width="2" stroke-linecap="round"/>
    </svg>`),
  },
  {
    id: 'fox',
    key: 'preset:fox',
    label: '灵狐产品',
    src: svgDataUri(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 80 80">
      <defs><linearGradient id="g8" x1="0" y1="0" x2="1" y2="1"><stop offset="0%" stop-color="#fb7185"/><stop offset="100%" stop-color="#f43f5e"/></linearGradient></defs>
      <rect width="80" height="80" rx="40" fill="url(#g8)"/>
      <polygon points="18,36 22,15 36,27" fill="#ea580c"/><polygon points="62,36 58,15 44,27" fill="#ea580c"/>
      <path d="M18 42c0-11 10-18 22-18s22 7 22 18c0 12-12 22-22 22s-22-10-22-22z" fill="#f97316"/>
      <path d="M20 46c6 0 12 4 20 18-10 0-18-8-20-18zM60 46c-6 0-12 4-20 18 10 0 18-8 20-18z" fill="#fff7ed"/>
      <circle cx="32" cy="42" r="2.6" fill="#1f2937"/><circle cx="48" cy="42" r="2.6" fill="#1f2937"/>
      <circle cx="40" cy="54" r="3" fill="#1f2937"/>
    </svg>`),
  },
  {
    id: 'owl',
    key: 'preset:owl',
    label: '夜猫专家',
    src: svgDataUri(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 80 80">
      <defs><linearGradient id="g9" x1="0" y1="0" x2="1" y2="1"><stop offset="0%" stop-color="#7c3aed"/><stop offset="100%" stop-color="#c084fc"/></linearGradient></defs>
      <rect width="80" height="80" rx="40" fill="url(#g9)"/>
      <circle cx="40" cy="46" r="22" fill="#4c1d95"/>
      <circle cx="32" cy="40" r="8.5" fill="#fef3c7"/><circle cx="48" cy="40" r="8.5" fill="#fef3c7"/>
      <circle cx="32" cy="40" r="4" fill="#1e1b4b"/><circle cx="48" cy="40" r="4" fill="#1e1b4b"/>
      <circle cx="33.5" cy="38.5" r="1.4" fill="#fff"/><circle cx="49.5" cy="38.5" r="1.4" fill="#fff"/>
      <polygon points="40,44 36,51 44,51" fill="#f59e0b"/>
      <path d="M24 25l8 5M56 25l-8 5" stroke="#ddd6fe" stroke-width="3" stroke-linecap="round"/>
    </svg>`),
  },
  {
    id: 'rocket',
    key: 'preset:rocket',
    label: '发布领航员',
    src: svgDataUri(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 80 80">
      <defs><linearGradient id="g10" x1="0" y1="0" x2="1" y2="1"><stop offset="0%" stop-color="#ef4444"/><stop offset="100%" stop-color="#f97316"/></linearGradient></defs>
      <rect width="80" height="80" rx="40" fill="url(#g10)"/>
      <path d="M40 14c10 8 13 20 13 33H27c0-13 3-25 13-33z" fill="#f8fafc"/>
      <circle cx="40" cy="33" r="6" fill="#0ea5e9" stroke="#cbd5e1" stroke-width="2"/>
      <polygon points="27,40 18,52 27,50" fill="#fde047"/><polygon points="53,40 62,52 53,50" fill="#fde047"/>
      <path d="M34 49h12l-6 15z" fill="#fef08a"/>
    </svg>`),
  },
  {
    id: 'shield',
    key: 'preset:shield',
    label: '安全守护者',
    src: svgDataUri(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 80 80">
      <defs><linearGradient id="g11" x1="0" y1="0" x2="1" y2="1"><stop offset="0%" stop-color="#059669"/><stop offset="100%" stop-color="#0d9488"/></linearGradient></defs>
      <rect width="80" height="80" rx="40" fill="url(#g11)"/>
      <path d="M40 16l20 8v15c0 14-8.5 23-20 27-11.5-4-20-13-20-27V24l20-8z" fill="#ecfdf5"/>
      <path d="M31 41l6 6 13-14" fill="none" stroke="#059669" stroke-width="4.5" stroke-linecap="round" stroke-linejoin="round"/>
    </svg>`),
  },
  {
    id: 'minimal',
    key: 'preset:minimal',
    label: '设计师插画',
    src: svgDataUri(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 80 80">
      <defs><linearGradient id="g12" x1="0" y1="0" x2="1" y2="1"><stop offset="0%" stop-color="#ec4899"/><stop offset="100%" stop-color="#8b5cf6"/></linearGradient></defs>
      <rect width="80" height="80" rx="40" fill="url(#g12)"/>
      <circle cx="40" cy="34" r="15" fill="#fef3c7"/>
      <path d="M23 35c0-13 7-20 17-20s17 7 17 20c-3-9-9-11-17-11s-14 2-17 11z" fill="#4c1d95"/>
      <circle cx="34" cy="35" r="2" fill="#3b0764"/><circle cx="46" cy="35" r="2" fill="#3b0764"/>
      <path d="M35 42q5 3.5 10 0" fill="none" stroke="#be185d" stroke-width="2" stroke-linecap="round"/>
      <path d="M18 72c3-14 11-20 22-20s19 6 22 20z" fill="#fdf2f8"/>
    </svg>`),
  },
];

const PRESET_MAP = new Map(PRESET_AVATARS.map((a) => [a.key, a.src]));

export function resolveAvatarSrc(avatar?: string | null): string | undefined {
  if (!avatar) return undefined;
  const trimmed = avatar.trim();
  if (!trimmed) return undefined;
  const found = PRESET_MAP.get(trimmed);
  if (found) return found;
  if (trimmed.startsWith('http://') || trimmed.startsWith('https://') || trimmed.startsWith('/') || trimmed.startsWith('data:image/')) {
    return trimmed;
  }
  return undefined;
}
