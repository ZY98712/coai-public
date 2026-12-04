// freshReload (19.89): reload after a site update so that nothing old
// survives. A plain reload was not always enough: an iPhone kept failing to
// open a page after an update until the site data was cleared (a private
// tab worked). So the site's offline caches and its service worker are
// dropped first (the worker is registered again on the next load), and the
// page is asked for with a one-time "_r" mark so no cache can answer with
// the old page.
export const freshReloadParam = "_r";

export async function freshReload(): Promise<void> {
  try {
    if ("serviceWorker" in navigator) {
      const registrations = await navigator.serviceWorker.getRegistrations();
      await Promise.all(registrations.map((r) => r.unregister()));
    }
  } catch {
    // not available (private mode, old browser): reload anyway
  }
  try {
    if ("caches" in window) {
      const keys = await caches.keys();
      await Promise.all(keys.map((key) => caches.delete(key)));
    }
  } catch {
    // same
  }
  try {
    const url = new URL(window.location.href);
    url.searchParams.set(freshReloadParam, Date.now().toString(36));
    window.location.replace(url.toString());
  } catch {
    window.location.reload();
  }
}

// dropFreshReloadMark removes the "_r" mark from the address bar once the
// new page is up.
export function dropFreshReloadMark() {
  try {
    const url = new URL(window.location.href);
    if (!url.searchParams.has(freshReloadParam)) return;
    url.searchParams.delete(freshReloadParam);
    window.history.replaceState(
      window.history.state,
      "",
      url.pathname + url.search + url.hash,
    );
  } catch {
    // keep it: harmless
  }
}
