import { lazy, Suspense } from "react";
import { cn } from "@/components/ui/lib/utils.ts";

// The Markdown renderer (with math, diagrams and code highlighting) is
// about a third of the site's code: it is loaded right after the page
// shows instead of before (19.77). Until then the text is shown as it is.

type MarkdownModule = typeof import("./MarkdownRenderer.tsx");

let loadingRenderer: Promise<MarkdownModule> | null = null;

export function loadMarkdown(): Promise<MarkdownModule> {
  if (!loadingRenderer) {
    loadingRenderer = import("./MarkdownRenderer.tsx");
    loadingRenderer.catch(() => (loadingRenderer = null));
  }
  return loadingRenderer;
}

const Renderer = lazy(() => loadMarkdown());
const CodeRenderer = lazy(() =>
  loadMarkdown().then((m) => ({ default: m.CodeMarkdown })),
);

type MarkdownProps = {
  children: string;
  className?: string;
  acceptHtml?: boolean;
  codeStyle?: string;
  loading?: boolean;
};

function PlainText({
  children,
  className,
}: {
  children: string;
  className?: string;
}) {
  return (
    <div
      className={cn("markdown-body whitespace-pre-wrap break-words", className)}
    >
      {children}
    </div>
  );
}

function Markdown(props: MarkdownProps) {
  return (
    <Suspense
      fallback={
        <PlainText className={props.className}>{props.children}</PlainText>
      }
    >
      <Renderer {...props} />
    </Suspense>
  );
}

type CodeMarkdownProps = MarkdownProps & {
  filename: string;
  language?: string;
};

export function CodeMarkdown(props: CodeMarkdownProps) {
  return (
    <Suspense
      fallback={
        <PlainText className={props.className}>{props.children}</PlainText>
      }
    >
      <CodeRenderer {...props} />
    </Suspense>
  );
}

export default Markdown;
