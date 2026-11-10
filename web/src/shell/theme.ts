import { useCallback, useEffect, useState } from "react";

export type Theme = "light" | "dark";

const themeStorageKey = "rallypilot-theme";

function readStoredTheme(): Theme | null {
  try {
    const stored = localStorage.getItem(themeStorageKey);
    return stored === "light" || stored === "dark" ? stored : null;
  } catch {
    return null;
  }
}

function systemTheme(): Theme {
  return matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
}

/** Follows the system theme until the operator picks one, then remembers that choice. */
export function useTheme(): [Theme, () => void] {
  const [theme, setTheme] = useState<Theme>(() => readStoredTheme() ?? systemTheme());

  useEffect(() => {
    document.documentElement.dataset.theme = theme;
  }, [theme]);

  const toggleTheme = useCallback(() => {
    setTheme((current) => {
      const next = current === "dark" ? "light" : "dark";
      try {
        localStorage.setItem(themeStorageKey, next);
      } catch {
        // A blocked storage only means the choice is not remembered.
      }
      return next;
    });
  }, []);

  return [theme, toggleTheme];
}

const sidebarStorageKey = "rallypilot-sidebar-collapsed";

/** Remembers whether the side menu is folded down to icons. */
export function useSidebarCollapsed(): [boolean, () => void] {
  const [collapsed, setCollapsed] = useState(() => {
    try {
      return localStorage.getItem(sidebarStorageKey) === "1";
    } catch {
      return false;
    }
  });
  const toggleCollapsed = useCallback(() => {
    setCollapsed((current) => {
      try {
        localStorage.setItem(sidebarStorageKey, current ? "0" : "1");
      } catch {
        // A blocked storage only means the choice is not remembered.
      }
      return !current;
    });
  }, []);
  return [collapsed, toggleCollapsed];
}
