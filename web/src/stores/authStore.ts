import { create } from 'zustand';
import { api, CurrentUser, setStoredToken } from '../api/client';

interface AuthState {
  user: CurrentUser | null;
  loading: boolean;
  platformName: string;
  fetchUser: () => Promise<CurrentUser | null>;
  setUser: (u: CurrentUser | null) => void;
  setPlatformName: (name: string) => void;
  hasPerm: (perm: string) => boolean;
  logout: () => Promise<void>;
}

export const useAuthStore = create<AuthState>((set, get) => ({
  user: null,
  loading: true,
  platformName: 'AI自动化开发平台',

  fetchUser: async () => {
    set({ loading: true });
    try {
      const user = await api.currentUser();
      const name = user.platform_name || 'AI自动化开发平台';
      document.title = name;
      set({ user, loading: false, platformName: name });
      return user;
    } catch {
      set({ user: null, loading: false });
      return null;
    }
  },

  setUser: (user) => {
    const name = user?.platform_name || get().platformName;
    document.title = name;
    set({ user, loading: false, platformName: name });
  },

  setPlatformName: (platformName) => {
    document.title = platformName;
    set({ platformName });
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
