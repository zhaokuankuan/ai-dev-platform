import { create } from 'zustand';

export type ThemeMode = 'light' | 'dark';
export type UIStyle = 'standard' | 'compact' | 'business' | 'eyecare';

interface UIState {
  theme: ThemeMode;
  uiStyle: UIStyle;
  siderCollapsed: boolean;
  selectedProjectId: number | undefined;
  setTheme: (theme: ThemeMode) => void;
  setUIStyle: (style: UIStyle) => void;
  toggleSider: () => void;
  setSelectedProjectId: (id?: number) => void;
  applyDOM: () => void;
}

const getInitial = <T extends string>(key: string, fallback: T): T => {
  try {
    return (localStorage.getItem(key) as T) || fallback;
  } catch {
    return fallback;
  }
};

export const useUIStore = create<UIState>((set, get) => ({
  theme: getInitial<ThemeMode>('aidev_theme', 'light'),
  uiStyle: getInitial<UIStyle>('aidev_style', 'standard'),
  siderCollapsed: false,
  selectedProjectId: undefined,

  setTheme: (theme) => {
    try {
      localStorage.setItem('aidev_theme', theme);
    } catch {
      // ignore
    }
    set({ theme });
    get().applyDOM();
  },

  setUIStyle: (uiStyle) => {
    try {
      localStorage.setItem('aidev_style', uiStyle);
    } catch {
      // ignore
    }
    set({ uiStyle });
    get().applyDOM();
  },

  toggleSider: () => set((s) => ({ siderCollapsed: !s.siderCollapsed })),

  setSelectedProjectId: (selectedProjectId) => set({ selectedProjectId }),

  applyDOM: () => {
    const { theme, uiStyle } = get();
    if (theme === 'dark') {
      document.body.setAttribute('theme-mode', 'dark');
    } else {
      document.body.removeAttribute('theme-mode');
    }
    document.body.setAttribute('data-ui-style', uiStyle);
  },
}));
