import { ref } from 'vue';

export type ThemeMode = 'dark' | 'light';

const STORAGE_KEY = 'asic_monitor_theme';
const theme = ref<ThemeMode>('dark');

function applyTheme(mode: ThemeMode) {
  theme.value = mode;
  const root = document.documentElement;
  if (mode === 'light') {
    root.classList.add('light');
  } else {
    root.classList.remove('light');
  }
  try {
    localStorage.setItem(STORAGE_KEY, mode);
  } catch {
    // ignore storage errors
  }
}

export function initTheme() {
  let saved: ThemeMode = 'dark';
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (raw === 'light' || raw === 'dark') {
      saved = raw;
    }
  } catch {
    saved = 'dark';
  }
  applyTheme(saved);
}

export function useTheme() {
  const toggleTheme = () => {
    applyTheme(theme.value === 'dark' ? 'light' : 'dark');
  };

  const setTheme = (mode: ThemeMode) => {
    applyTheme(mode);
  };

  return {
    theme,
    toggleTheme,
    setTheme,
  };
}