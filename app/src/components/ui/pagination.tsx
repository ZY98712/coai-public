import * as React from "react";
import {
  ChevronLeft,
  ChevronRight,
  ChevronsLeft,
  ChevronsRight,
  MoreHorizontal,
} from "lucide-react";
import { useTranslation } from "react-i18next";

import { cn } from "@/components/ui/lib/utils";
import { ButtonProps, buttonVariants } from "@/components/ui/button";

const Pagination = ({ ...props }: React.ComponentProps<"nav">) => (
  <nav role="navigation" aria-label="pagination" {...props} />
);
Pagination.displayName = "Pagination";

const PaginationContent = React.forwardRef<
  HTMLUListElement,
  React.ComponentProps<"ul">
>(({ className, ...props }, ref) => (
  <ul
    ref={ref}
    className={cn("flex flex-row items-center gap-1", className)}
    {...props}
  />
));
PaginationContent.displayName = "PaginationContent";

const PaginationItem = React.forwardRef<
  HTMLLIElement,
  React.ComponentProps<"li">
>(({ className, ...props }, ref) => (
  <li
    ref={ref}
    className={cn("cursor-pointer select-none", className)}
    {...props}
  />
));
PaginationItem.displayName = "PaginationItem";

type PaginationLinkProps = {
  isActive?: boolean;
} & Pick<ButtonProps, "size"> &
  React.ComponentProps<"a">;

const PaginationLink = ({
  className,
  isActive,
  size = "icon",
  ...props
}: PaginationLinkProps) => (
  <a
    aria-current={isActive ? "page" : undefined}
    className={cn(
      buttonVariants({
        variant: isActive ? "outline" : "ghost",
        size,
      }),
      className,
    )}
    {...props}
  />
);
PaginationLink.displayName = "PaginationLink";

const PaginationPrevious = ({
  className,
  ...props
}: React.ComponentProps<typeof PaginationLink>) => (
  <PaginationLink
    aria-label="Go to previous page"
    size="icon"
    className={cn("gap-1", className)}
    {...props}
  >
    <ChevronLeft className="h-4 w-4" />
  </PaginationLink>
);
PaginationPrevious.displayName = "PaginationPrevious";

const PaginationNext = ({
  className,
  ...props
}: React.ComponentProps<typeof PaginationLink>) => (
  <PaginationLink
    aria-label="Go to next page"
    size="icon"
    className={cn("gap-1", className)}
    {...props}
  >
    <ChevronRight className="h-4 w-4" />
  </PaginationLink>
);
PaginationNext.displayName = "PaginationNext";

const PaginationEllipsis = ({
  className,
  ...props
}: React.ComponentProps<"span">) => (
  <span
    aria-hidden
    className={cn("flex h-9 w-9 items-center justify-center", className)}
    {...props}
  >
    <MoreHorizontal className="h-4 w-4" />
  </span>
);
PaginationEllipsis.displayName = "PaginationEllipsis";

type PaginationActionProps = React.ComponentProps<"div"> & {
  current: number;
  total: number;
  offset?: boolean;
  onPageChange: (page: number) => void;
  notCentered?: boolean;
};

// PaginationAction: first / previous / up to three page numbers / next /
// last, and a box to jump to a page (19.74: the "…" could not be clicked,
// so far pages were reached one page at a time). `current` is 0-based with
// `offset`, 1-based without; `total` is the number of pages.
const PaginationAction = ({
  current,
  total,
  offset = false,
  className,
  onPageChange,
  // eslint-disable-next-line @typescript-eslint/no-unused-vars
  children,
  notCentered,
  ...props
}: PaginationActionProps) => {
  const { t } = useTranslation();
  const [draft, setDraft] = React.useState("");
  const shift = offset ? 1 : 0;
  const real = current + shift; // the page shown, from 1
  const pages = Math.max(total, real);

  const go = (page: number) => {
    const target = Math.min(Math.max(1, page), Math.max(1, pages));
    if (target !== real) onPageChange(target - shift);
  };
  const jump = () => {
    const n = parseInt(draft.trim(), 10);
    setDraft("");
    if (!isNaN(n)) go(n);
  };

  const first = Math.max(1, Math.min(real - 1, pages - 2));
  const numbers: number[] = [];
  for (let n = first; n <= Math.min(pages, first + 2); n++) numbers.push(n);

  const hasPrev = real > 1;
  const hasNext = real < pages;
  const off = "pointer-events-none opacity-40";

  return (
    <Pagination
      className={cn(
        "py-4",
        !notCentered && "mx-auto flex w-full justify-center",
        className,
      )}
      {...props}
    >
      <PaginationContent className={`flex-wrap justify-center`}>
        {pages > 3 && (
          <PaginationItem
            className={cn(!hasPrev && off)}
            onClick={() => hasPrev && go(1)}
          >
            <PaginationLink aria-label={t("pagination.first")}>
              <ChevronsLeft className="h-4 w-4" />
            </PaginationLink>
          </PaginationItem>
        )}
        <PaginationItem
          className={cn(!hasPrev && off)}
          onClick={() => hasPrev && go(real - 1)}
        >
          <PaginationPrevious />
        </PaginationItem>

        {numbers.map((n) => (
          <PaginationItem key={n} onClick={() => go(n)}>
            <PaginationLink isActive={n === real}>{n}</PaginationLink>
          </PaginationItem>
        ))}

        <PaginationItem
          className={cn(!hasNext && off)}
          onClick={() => hasNext && go(real + 1)}
        >
          <PaginationNext />
        </PaginationItem>
        {pages > 3 && (
          <PaginationItem
            className={cn(!hasNext && off)}
            onClick={() => hasNext && go(pages)}
          >
            <PaginationLink aria-label={t("pagination.last")}>
              <ChevronsRight className="h-4 w-4" />
            </PaginationLink>
          </PaginationItem>
        )}

        {pages > 3 && (
          <li
            className={`ml-1 flex flex-row items-center gap-1.5 text-sm text-muted-foreground whitespace-nowrap`}
          >
            <span>{t("pagination.jump")}</span>
            <input
              aria-label={t("pagination.jump")}
              inputMode="numeric"
              className={`h-9 w-14 rounded-md border border-input bg-background px-2 text-center text-sm text-foreground outline-none focus-visible:ring-1 focus-visible:ring-ring`}
              placeholder={String(real)}
              value={draft}
              onChange={(e) => setDraft(e.target.value.replace(/[^0-9]/g, ""))}
              onKeyDown={(e) => {
                if (e.key === "Enter") jump();
              }}
              onBlur={() => draft && jump()}
            />
            <span>{t("pagination.of", { total: pages })}</span>
          </li>
        )}
      </PaginationContent>
    </Pagination>
  );
};
PaginationAction.displayName = "PaginationAction";

export {
  Pagination,
  PaginationContent,
  PaginationEllipsis,
  PaginationItem,
  PaginationLink,
  PaginationNext,
  PaginationPrevious,
  PaginationAction,
};
