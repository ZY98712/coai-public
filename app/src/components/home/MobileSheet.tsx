import React, { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { cn } from "@/components/ui/lib/utils.ts";

// A panel that slides up from the bottom of a phone screen (the "+" of the
// chat input). Drag it down, or tap outside, to close it.

type MobileSheetProps = {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title?: string;
  children: React.ReactNode;
};

const CloseDistance = 72; // px dragged down to close
const CloseSpeed = 0.5; // px per ms: a quick flick closes as well

function MobileSheet({
  open,
  onOpenChange,
  title,
  children,
}: MobileSheetProps) {
  const [drag, setDrag] = useState(0);
  const start = useRef<{ y: number; t: number } | null>(null);

  useEffect(() => {
    if (!open) setDrag(0);
  }, [open]);

  // the back key / Escape closes it
  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onOpenChange(false);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open]);

  const onPointerDown = (e: React.PointerEvent) => {
    // buttons and switches inside still get their taps
    start.current = { y: e.clientY, t: performance.now() };
  };
  const onPointerMove = (e: React.PointerEvent) => {
    if (!start.current) return;
    const dy = e.clientY - start.current.y;
    if (dy > 4) {
      (e.currentTarget as HTMLElement).setPointerCapture?.(e.pointerId);
      setDrag(dy);
    }
  };
  const onPointerEnd = (e: React.PointerEvent) => {
    if (!start.current) return;
    const dy = e.clientY - start.current.y;
    const speed = dy / Math.max(1, performance.now() - start.current.t);
    start.current = null;
    if (dy > CloseDistance || (dy > 24 && speed > CloseSpeed)) {
      onOpenChange(false);
    }
    setDrag(0);
  };

  return createPortal(
    <>
      <div
        className={cn(
          "fixed inset-0 z-[70] bg-black/40 transition-opacity duration-200",
          open ? "opacity-100" : "pointer-events-none opacity-0",
        )}
        onClick={() => onOpenChange(false)}
      />
      <div
        role="dialog"
        aria-modal="true"
        aria-label={title}
        aria-hidden={!open}
        className={cn(
          "mobile-sheet fixed inset-x-0 bottom-0 z-[71] rounded-t-[22px] border-t bg-card shadow-2xl",
          drag === 0 && "transition-transform duration-200 ease-out",
          !open && "pointer-events-none",
        )}
        style={{
          transform: open ? `translateY(${drag}px)` : "translateY(105%)",
          paddingBottom: "calc(0.75rem + env(safe-area-inset-bottom))",
        }}
      >
        {/* the handle: drag it down to close (the browser must not take the
            gesture for a scroll, hence touch-action: none here) */}
        <div
          className={`mobile-sheet-handle`}
          onPointerDown={onPointerDown}
          onPointerMove={onPointerMove}
          onPointerUp={onPointerEnd}
          onPointerCancel={onPointerEnd}
        >
          <div className={`flex justify-center pb-1 pt-2.5`}>
            <span
              className={`h-1.5 w-10 rounded-full bg-muted-foreground/30`}
            />
          </div>
          {title && (
            <div
              className={`px-5 pb-2 text-sm font-medium text-muted-foreground`}
            >
              {title}
            </div>
          )}
        </div>
        <div className={`mobile-sheet-body`}>{children}</div>
      </div>
    </>,
    document.body,
  );
}

export default MobileSheet;
