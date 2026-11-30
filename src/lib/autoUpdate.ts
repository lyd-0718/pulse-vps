const RELOAD_STAMP = "prism_auto_reload_at";

/**
 * Keeps an open tab on the latest deployed build.
 *
 * This console is usually left open for days, and a single-page app never reloads itself, so a tab
 * opened before a deploy keeps running the old UI until someone refreshes it by hand. The page asks
 * the server for index.html (which is served no-cache) whenever the tab becomes visible or regains
 * focus, and every few minutes; if the entry script named there differs from the one that is
 * running, it reloads.
 *
 * The reload waits while a dialog is open or a field has focus so it never discards something being
 * typed, and it is rate-limited so a misbehaving cache can never cause a reload loop. The hash route
 * survives the reload, so the same page comes back.
 */
export function startAutoUpdate(): () => void {
  const running = document
    .querySelector<HTMLScriptElement>('script[type="module"][src*="/assets/index-"]')
    ?.getAttribute("src");
  // The dev server has no hashed entry script: nothing to compare against.
  if (!running) return () => {};

  let newerBuildSeen = false;
  let checking = false;
  let stopped = false;

  const safeToReload = (): boolean => {
    if (document.hidden) return true;
    if (document.querySelector('[role="dialog"], [aria-modal="true"]')) return false;
    const el = document.activeElement;
    if (
      el instanceof HTMLInputElement ||
      el instanceof HTMLTextAreaElement ||
      el instanceof HTMLSelectElement ||
      (el instanceof HTMLElement && el.isContentEditable)
    ) {
      return false;
    }
    return true;
  };

  const reloadIfPossible = () => {
    if (stopped || !newerBuildSeen || !safeToReload()) return;
    try {
      const last = Number(sessionStorage.getItem(RELOAD_STAMP) || 0);
      if (Date.now() - last < 60_000) return;
      sessionStorage.setItem(RELOAD_STAMP, String(Date.now()));
    } catch {
      // Storage unavailable: reload once without the loop guard rather than staying stale.
      newerBuildSeen = false;
    }
    window.location.reload();
  };

  const check = async () => {
    if (stopped || checking) return;
    checking = true;
    try {
      const res = await fetch("/", { cache: "no-store", headers: { Accept: "text/html" } });
      if (res.ok) {
        const deployed = (await res.text()).match(/\/assets\/index-[\w-]+\.js/)?.[0];
        if (deployed && deployed !== running) newerBuildSeen = true;
      }
    } catch {
      // Offline or mid-deploy: the next trigger tries again.
    } finally {
      checking = false;
    }
    reloadIfPossible();
  };

  const onAttention = () => {
    if (!document.hidden) void check();
  };
  document.addEventListener("visibilitychange", onAttention);
  window.addEventListener("focus", onAttention);
  const poll = window.setInterval(() => void check(), 5 * 60_000);
  // A newer build that could not be applied yet (dialog open, field focused) is retried shortly.
  const retry = window.setInterval(reloadIfPossible, 15_000);

  return () => {
    stopped = true;
    document.removeEventListener("visibilitychange", onAttention);
    window.removeEventListener("focus", onAttention);
    window.clearInterval(poll);
    window.clearInterval(retry);
  };
}
