import { useCallback, useSyncExternalStore, type AnchorHTMLAttributes, type MouseEvent } from "react";

const navigationEvent = "rallypilot:navigate";

function subscribe(listener: () => void) {
  window.addEventListener("popstate", listener);
  window.addEventListener(navigationEvent, listener);
  return () => {
    window.removeEventListener("popstate", listener);
    window.removeEventListener(navigationEvent, listener);
  };
}

/** Moves to another page without reloading. */
export function navigate(to: string, options: { replace?: boolean } = {}) {
  if (options.replace) {
    history.replaceState(null, "", to);
  } else {
    history.pushState(null, "", to);
  }
  window.dispatchEvent(new Event(navigationEvent));
}

export function usePathname(): string {
  return useSyncExternalStore(subscribe, () => location.pathname);
}

/** One query parameter, kept in the URL so a reload stays on the same view. */
export function useQueryParam(name: string, fallback: string): [string, (value: string) => void] {
  const search = useSyncExternalStore(subscribe, () => location.search);
  const value = new URLSearchParams(search).get(name) ?? fallback;
  const setValue = useCallback(
    (next: string) => {
      const params = new URLSearchParams(location.search);
      params.set(name, next);
      navigate(`${location.pathname}?${params}`, { replace: true });
    },
    [name],
  );
  return [value, setValue];
}

export function Link({ href, onClick, ...rest }: AnchorHTMLAttributes<HTMLAnchorElement> & { href: string }) {
  function follow(event: MouseEvent<HTMLAnchorElement>) {
    onClick?.(event);
    // Leaves modified clicks to the browser, so opening in a new tab still works.
    if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey) {
      return;
    }
    event.preventDefault();
    navigate(href);
  }
  return <a href={href} onClick={follow} {...rest} />;
}
