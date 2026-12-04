import type { PptOutline, PptSlide } from "@/api/ppt.ts";
import type pptxgen from "pptxgenjs";

// Slide themes shared by the in-page preview and the .pptx builder. Colors
// are hex without "#", as pptxgenjs expects.
export type PptTheme = {
  id: string;
  background: string; // content slides
  cover: string; // title, section and closing slides
  coverText: string;
  primary: string; // slide titles
  accent: string; // bars, numbers, highlights
  text: string;
  muted: string;
  card: string; // card / column background
};

export const pptThemes: PptTheme[] = [
  {
    id: "business",
    background: "FFFFFF",
    cover: "1E3A8A",
    coverText: "FFFFFF",
    primary: "1E3A8A",
    accent: "3B82F6",
    text: "1F2937",
    muted: "6B7280",
    card: "EFF6FF",
  },
  {
    id: "tech",
    background: "0F172A",
    cover: "020617",
    coverText: "E0F2FE",
    primary: "38BDF8",
    accent: "22D3EE",
    text: "E2E8F0",
    muted: "94A3B8",
    card: "1E293B",
  },
  {
    id: "fresh",
    background: "FFFFFF",
    cover: "065F46",
    coverText: "FFFFFF",
    primary: "047857",
    accent: "10B981",
    text: "1F2937",
    muted: "6B7280",
    card: "ECFDF5",
  },
  {
    id: "warm",
    background: "FFFBF5",
    cover: "9A3412",
    coverText: "FFFFFF",
    primary: "C2410C",
    accent: "F97316",
    text: "292524",
    muted: "78716C",
    card: "FFEDD5",
  },
  {
    id: "elegant",
    background: "FFFFFF",
    cover: "4C1D95",
    coverText: "FFFFFF",
    primary: "6D28D9",
    accent: "A78BFA",
    text: "1F2937",
    muted: "6B7280",
    card: "F5F3FF",
  },
  {
    id: "minimal",
    background: "FFFFFF",
    cover: "111827",
    coverText: "FFFFFF",
    primary: "111827",
    accent: "6B7280",
    text: "111827",
    muted: "6B7280",
    card: "F3F4F6",
  },
];

export function getPptTheme(id: string): PptTheme {
  return pptThemes.find((t) => t.id === id) ?? pptThemes[0];
}

// The number shown on section slides ("01", "02", ...).
export function sectionNumbers(slides: PptSlide[]): Map<number, string> {
  const numbers = new Map<number, string>();
  let n = 0;
  slides.forEach((slide, i) => {
    if (slide.layout === "section") {
      n += 1;
      numbers.set(i, String(n).padStart(2, "0"));
    }
  });
  return numbers;
}

const W = 13.333; // LAYOUT_WIDE, inches
const H = 7.5;
const font = "Microsoft YaHei";

function safeFileName(title: string): string {
  const name = title
    .replace(/[\\/:*?"<>|\r\n]+/g, " ")
    .trim()
    .slice(0, 60);
  return name || "presentation";
}

// buildPptx lays the outline out on 16:9 slides and downloads the file.
export async function buildPptx(outline: PptOutline, themeId: string) {
  const { default: PptxGenJS } = await import("pptxgenjs");
  const theme = getPptTheme(themeId);
  const pptx = new PptxGenJS();
  pptx.layout = "LAYOUT_WIDE";
  pptx.title = outline.title;

  const numbers = sectionNumbers(outline.slides);
  const total = outline.slides.length + 2;

  const footer = (slide: pptxgen.Slide, index: number) => {
    slide.addText(outline.title, {
      x: 0.6,
      y: H - 0.5,
      w: 8,
      h: 0.3,
      fontFace: font,
      fontSize: 10,
      color: theme.muted,
    });
    slide.addText(`${index} / ${total}`, {
      x: W - 2.1,
      y: H - 0.5,
      w: 1.5,
      h: 0.3,
      fontFace: font,
      fontSize: 10,
      color: theme.muted,
      align: "right",
    });
  };

  const heading = (slide: pptxgen.Slide, title: string) => {
    slide.addShape(pptx.ShapeType.rect, {
      x: 0.6,
      y: 0.55,
      w: 0.12,
      h: 0.62,
      fill: { color: theme.accent },
      line: { color: theme.accent },
    });
    slide.addText(title, {
      x: 0.9,
      y: 0.45,
      w: W - 1.6,
      h: 0.82,
      fontFace: font,
      fontSize: 28,
      bold: true,
      color: theme.primary,
      valign: "middle",
    });
  };

  const bulletText = (items: string[], size: number, color: string) =>
    items.map((item) => ({
      text: item,
      options: {
        bullet: { code: "25CF" },
        fontSize: size,
        color,
        breakLine: true,
        paraSpaceAfter: 14,
      },
    }));

  // Cover
  const cover = pptx.addSlide();
  cover.background = { color: theme.cover };
  cover.addShape(pptx.ShapeType.rect, {
    x: 0.9,
    y: 2.55,
    w: 1.2,
    h: 0.1,
    fill: { color: theme.accent },
    line: { color: theme.accent },
  });
  cover.addText(outline.title, {
    x: 0.9,
    y: 2.8,
    w: W - 1.8,
    h: 1.5,
    fontFace: font,
    fontSize: 40,
    bold: true,
    color: theme.coverText,
    valign: "top",
    fit: "shrink",
  });
  if (outline.subtitle) {
    cover.addText(outline.subtitle, {
      x: 0.9,
      y: 4.4,
      w: W - 1.8,
      h: 0.8,
      fontFace: font,
      fontSize: 20,
      color: theme.coverText,
      transparency: 20,
    });
  }

  outline.slides.forEach((s, i) => {
    const slide = pptx.addSlide();
    const index = i + 2;
    if (s.notes) slide.addNotes(s.notes);

    if (s.layout === "section") {
      slide.background = { color: theme.cover };
      slide.addText(numbers.get(i) ?? "", {
        x: 0.9,
        y: 2.0,
        w: 3,
        h: 1.4,
        fontFace: font,
        fontSize: 72,
        bold: true,
        color: theme.accent,
      });
      slide.addText(s.title, {
        x: 0.9,
        y: 3.5,
        w: W - 1.8,
        h: 1.2,
        fontFace: font,
        fontSize: 36,
        bold: true,
        color: theme.coverText,
      });
      return;
    }

    slide.background = { color: theme.background };
    footer(slide, index);

    switch (s.layout) {
      case "two_column": {
        heading(slide, s.title);
        [s.left, s.right].forEach((col, c) => {
          if (!col) return;
          const x = 0.6 + c * 6.15;
          slide.addShape(pptx.ShapeType.roundRect, {
            x,
            y: 1.6,
            w: 5.95,
            h: 5.0,
            fill: { color: theme.card },
            line: { color: theme.card },
            rectRadius: 0.12,
          });
          slide.addText(col.heading, {
            x: x + 0.35,
            y: 1.8,
            w: 5.3,
            h: 0.6,
            fontFace: font,
            fontSize: 20,
            bold: true,
            color: theme.accent,
          });
          slide.addText(bulletText(col.bullets, 18, theme.text), {
            x: x + 0.35,
            y: 2.5,
            w: 5.3,
            h: 3.9,
            fontFace: font,
            valign: "top",
          });
        });
        break;
      }
      case "stats": {
        heading(slide, s.title);
        const stats = s.stats ?? [];
        const gap = 0.3;
        const w = (W - 1.2 - gap * (stats.length - 1)) / stats.length;
        stats.forEach((st, k) => {
          const x = 0.6 + k * (w + gap);
          slide.addShape(pptx.ShapeType.roundRect, {
            x,
            y: 2.2,
            w,
            h: 3.4,
            fill: { color: theme.card },
            line: { color: theme.card },
            rectRadius: 0.12,
          });
          slide.addText(st.value, {
            x,
            y: 2.6,
            w,
            h: 1.4,
            fontFace: font,
            fontSize: 44,
            bold: true,
            color: theme.accent,
            align: "center",
            fit: "shrink",
          });
          slide.addText(st.label, {
            x: x + 0.25,
            y: 4.1,
            w: w - 0.5,
            h: 1.2,
            fontFace: font,
            fontSize: 18,
            color: theme.text,
            align: "center",
            valign: "top",
          });
        });
        break;
      }
      case "timeline": {
        heading(slide, s.title);
        const steps = s.steps ?? [];
        const span = W - 2.4;
        const step = steps.length > 1 ? span / (steps.length - 1) : 0;
        slide.addShape(pptx.ShapeType.line, {
          x: 1.2,
          y: 3.2,
          w: span,
          h: 0,
          line: { color: theme.accent, width: 3 },
        });
        steps.forEach((st, k) => {
          const cx = 1.2 + k * step;
          const w = Math.min(2.6, span / Math.max(steps.length - 1, 1));
          slide.addShape(pptx.ShapeType.ellipse, {
            x: cx - 0.2,
            y: 3.0,
            w: 0.4,
            h: 0.4,
            fill: { color: theme.accent },
            line: { color: theme.background, width: 3 },
          });
          slide.addText(st.title, {
            x: cx - w / 2,
            y: 3.6,
            w,
            h: 0.6,
            fontFace: font,
            fontSize: 18,
            bold: true,
            color: theme.primary,
            align: "center",
          });
          slide.addText(st.text, {
            x: cx - w / 2,
            y: 4.2,
            w,
            h: 1.8,
            fontFace: font,
            fontSize: 16,
            color: theme.text,
            align: "center",
            valign: "top",
          });
        });
        break;
      }
      case "quote": {
        slide.addText("“", {
          x: 0.9,
          y: 0.8,
          w: 2,
          h: 2,
          fontFace: "Georgia",
          fontSize: 140,
          color: theme.accent,
          bold: true,
        });
        slide.addText(s.quote ?? "", {
          x: 1.6,
          y: 2.2,
          w: W - 3.2,
          h: 2.6,
          fontFace: font,
          fontSize: 30,
          italic: true,
          color: theme.primary,
          align: "center",
          valign: "middle",
          fit: "shrink",
        });
        if (s.author) {
          slide.addText(`— ${s.author}`, {
            x: 1.6,
            y: 5.0,
            w: W - 3.2,
            h: 0.6,
            fontFace: font,
            fontSize: 18,
            color: theme.muted,
            align: "center",
          });
        }
        break;
      }
      default: {
        heading(slide, s.title);
        const bullets = s.bullets ?? [];
        const size = bullets.length > 5 ? 20 : bullets.length > 4 ? 22 : 24;
        slide.addText(bulletText(bullets, size, theme.text), {
          x: 0.9,
          y: 1.6,
          w: W - 1.8,
          h: 5.0,
          fontFace: font,
          valign: "top",
        });
      }
    }
  });

  // Closing
  const closing = pptx.addSlide();
  closing.background = { color: theme.cover };
  closing.addText(outline.closing || "Thank you", {
    x: 0.9,
    y: 2.6,
    w: W - 1.8,
    h: 1.6,
    fontFace: font,
    fontSize: 44,
    bold: true,
    color: theme.coverText,
    align: "center",
    valign: "middle",
  });
  closing.addShape(pptx.ShapeType.rect, {
    x: W / 2 - 0.6,
    y: 4.35,
    w: 1.2,
    h: 0.1,
    fill: { color: theme.accent },
    line: { color: theme.accent },
  });

  await pptx.writeFile({ fileName: `${safeFileName(outline.title)}.pptx` });
}
