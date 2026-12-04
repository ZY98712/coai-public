import React, { useEffect } from "react";
import { cn } from "@/components/ui/lib/utils.ts";
import { Check, Copy, Loader2 } from "lucide-react";
import { useDebouncedCallback } from "use-debounce";
import { copyClipboard } from "@/utils/dom.ts";

// mermaid is large: loaded the first time a diagram is drawn (19.77)
type MermaidAPI = typeof import("mermaid").default;
let loadingMermaid: Promise<MermaidAPI> | null = null;

function loadMermaid(): Promise<MermaidAPI> {
  if (!loadingMermaid) {
    loadingMermaid = import("mermaid").then(({ default: mermaid }) => {
      mermaid.initialize({
        // never run scripts or HTML from a diagram (19.70: a label with $$...$$
        // could run script in mermaid 10.9.0, GHSA-7rqq-prvp-x9jh)
        securityLevel: "strict",
        theme: "dark",
        themeCSS: `
           .node rect {
              stroke: #fff;
            }
        `,
        fontFamily:
          'Andika,ui-sans-serif,system-ui,-apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,"Helvetica Neue",Arial,"Noto Sans",sans-serif,"Apple Color Emoji","Segoe UI Emoji","Segoe UI Symbol","Noto Color Emoji"',
      });
      return mermaid;
    });
    loadingMermaid.catch(() => (loadingMermaid = null));
  }
  return loadingMermaid;
}

type MermaidProps = {
  children: string | React.ReactNode;
};

let renderCount = 0;

// Mermaid draws the diagram as SVG text kept in state. It used to draw into
// the element React fills with the source text: Mermaid marks an element it
// has drawn and skips it afterwards, so a diagram stayed at the first part
// that had arrived while the answer was still being written.
export function Mermaid({ children }: MermaidProps) {
  const source = children?.toString() || "";
  const [svg, setSvg] = React.useState<string>("");
  const [error, setError] = React.useState<boolean>(false);
  const [loading, setLoading] = React.useState<boolean>(false);
  const [copied, setCopied] = React.useState<boolean>(false);
  const latest = React.useRef(0);

  const createRenderTask = useDebouncedCallback(async (text: string) => {
    const task = ++latest.current;
    try {
      // math labels ($$...$$) are where the old mermaid bug ran HTML: such
      // a diagram is shown as its source instead (19.70)
      if (text.includes("$$")) throw new Error("math labels are not drawn");
      const mermaid = await loadMermaid();
      // check first: a half-written diagram is not an error yet
      await mermaid.parse(text);
      const { svg } = await mermaid.render(`mermaid-${++renderCount}`, text);
      if (task !== latest.current) return;
      setSvg(svg);
      setError(false);
    } catch (e) {
      if (task !== latest.current) return;
      setError(true);
      console.debug(`[mermaid] render failed: ${e}`);
    } finally {
      if (task === latest.current) setLoading(false);
    }
  }, 500);

  useEffect(() => {
    setLoading(true);
    createRenderTask(source);
  }, [source]);

  return (
    <div className={`whitespace-pre-wrap markdown-syntax`}>
      <div
        className={`markdown-syntax-header`}
        onClick={async () => {
          await copyClipboard(source);
          setCopied(true);
        }}
      >
        {copied ? (
          <Check className={`h-3 w-3`} />
        ) : (
          <Copy className={`h-3 w-3`} />
        )}
        <p>mermaid</p>
      </div>
      <div
        className={cn(
          "flex flex-row items-center justify-center text-primary select-none mb-4",
          !loading && !(error && !svg) && "hidden",
        )}
      >
        {loading && (
          <Loader2 className={`h-4 w-4 mr-2 animate-spin shrink-0`} />
        )}
        {loading ? "Rendering..." : "Failed to render"}
      </div>
      {svg ? (
        <div
          className={cn("mermaid flex justify-center", loading && "mt-2")}
          dangerouslySetInnerHTML={{ __html: svg }}
        />
      ) : (
        <pre className={`text-xs opacity-70`}>{source}</pre>
      )}
    </div>
  );
}

export function MarkdownMermaid({ children }: { children: React.ReactNode }) {
  return <Mermaid children={children} />;
}
