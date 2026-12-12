import { create } from 'zustand';
import { api, BrandConfig, CurrentUser, setStoredToken } from '../api/client';
import { applyBrandToDocument } from '../components/PlatformLogo';

const DEFAULT_BRAND: BrandConfig = {
  platform_name: 'AI自动化开发平台',
  subtitle: '智能项目研发与自动化交付平台',
  sider_tagline: '研发自动化中枢',
  logo: 'preset:orbit',
  version_label: 'v1.0',
  footer_text: '',
};

interface AuthState {
  user: CurrentUser | null;
  loading: boolean;
  platformName: string;
  brand: BrandConfig;
  fetchUser: () => Promise<CurrentUser | null>;
  setUser: (u: CurrentUser | null) => void;
  setPlatformName: (name: string) => void;
  setBrand: (b: Partial<BrandConfig>) => void;
  hasPerm: (perm: string) => boolean;
  logout: () => Promise<void>;
}

export const useAuthStore = create<AuthState>((set, get) => ({
  user: null,
  loading: true,
  platformName: DEFAULT_BRAND.platform_name,
  brand: DEFAULT_BRAND,

  fetchUser: async () => {
    set({ loading: true });
    try {
      const user = await api.currentUser();
      const merged: BrandConfig = {
        ...DEFAULT_BRAND,
        ...(user.brand || {}),
        platform_name: user.brand?.platform_name || user.platform_name || DEFAULT_BRAND.platform_name,
      };
      applyBrandToDocument(merged);
      set({ user, loading: false, platformName: merged.platform_name, brand: merged });
      return user;
    } catch {
      set({ user: null, loading: false });
      return null;
    }
  },

  setUser: (user) => {
    const merged: BrandConfig = {
      ...get().brand,
      ...(user?.brand || {}),
      platform_name: user?.brand?.platform_name || user?.platform_name || get().brand.platform_name,
    };
    applyBrandToDocument(merged);
    set({ user, loading: false, platformName: merged.platform_name, brand: merged });
  },

  setPlatformName: (platformName) => {
    const next = { ...get().brand, platform_name: platformName || DEFAULT_BRAND.platform_name };
    applyBrandToDocument(next);
    set({ platformName: next.platform_name, brand: next });
  },

  setBrand: (partial) => {
    const next: BrandConfig = { ...get().brand, ...partial };
    applyBrandToDocument(next);
    set({ platformName: next.platform_name, brand: next });
  },

  hasPerm: (perm) => {
    const u = get().user;
    if (!u) return false;
    if (u.is_system_admin) return true;
    return u.permissions.includes(perm);
  },

  logout: async () => {
    try {
      await api.logout();
    } catch {
      // ignore
    }
    setStoredToken('');
    set({ user: null });
    window.location.href = '/login';
  },
}));
