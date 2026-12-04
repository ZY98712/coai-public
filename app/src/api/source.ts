// Registration sources (19.103): remember where a visitor came from so the
// admin page can tell which promotion channel brings accounts and top-ups.
// A link's ?from= tag (or utm_source) wins and replaces an older one; with
// no tag, the site that sent the visitor is kept, if nothing is yet. The
// static pages (pricing, why, download) keep it the same way.

const sourceKey = "visit_source";
const sourceDays = 30;

type VisitSource = { from: string; ref: string; landing: string; at: number };

function readSource(): VisitSource | null {
  try {
    const old = JSON.parse(localStorage.getItem(sourceKey) || "null");
    if (!old || Date.now() - (old.at || 0) > sourceDays * 864e5) return null;
    return old as VisitSource;
  } catch {
    return null;
  }
}

export function captureSource() {
  try {
    const params = new URLSearchParams(window.location.search);
    const from = (params.get("from") || params.get("utm_source") || "")
      .trim()
      .slice(0, 64);
    let ref = "";
    if (document.referrer) {
      try {
        const r = new URL(document.referrer);
        if (r.host && r.host !== window.location.host)
          ref = r.host.slice(0, 80);
      } catch {
        // not a link
      }
    }
    const landing = window.location.pathname.slice(0, 120);
    if (from) {
      localStorage.setItem(
        sourceKey,
        JSON.stringify({ from, ref, landing, at: Date.now() }),
      );
    } else if (ref && !readSource()) {
      localStorage.setItem(
        sourceKey,
        JSON.stringify({ from: "", ref, landing, at: Date.now() }),
      );
    }
  } catch {
    // storage unavailable: the source is simply not counted
  }
}

// getSource is sent with the registration form.
export function getSource(): { from: string; ref: string; landing: string } {
  const s = readSource();
  return { from: s?.from ?? "", ref: s?.ref ?? "", landing: s?.landing ?? "" };
}
