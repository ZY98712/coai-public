import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { useDispatch, useSelector } from "react-redux";
import { toast } from "sonner";
import { Download, Presentation, RotateCw, Sparkles } from "lucide-react";

import {
  generatePptOutline,
  isChatModel,
  loadSavedPpt,
  PptOutline,
  PptSlide,
  pptMaxPages,
  pptMinPages,
  savePpt,
} from "@/api/ppt.ts";
import {
  buildPptx,
  getPptTheme,
  PptTheme,
  pptThemes,
  sectionNumbers,
} from "@/utils/pptx.ts";
import { selectModel, selectSupportModels } from "@/store/chat.ts";
import { refreshQuota } from "@/store/quota.ts";
import { AppDispatch } from "@/store";
import { Button } from "@/components/ui/button.tsx";
import { Input } from "@/components/ui/input.tsx";
import { Label } from "@/components/ui/label.tsx";
import { Textarea } from "@/components/ui/textarea.tsx";
import { ScrollArea } from "@/components/ui/scroll-area.tsx";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select.tsx";
import { cn } from "@/components/ui/lib/utils.ts";

const hex = (c: string) => `#${c}`;

type FrameProps = {
  theme: PptTheme;
  cover?: boolean;
  children: React.ReactNode;
  index: number;
  total: number;
  deckTitle: string;
};

// A 16:9 slide; sizes are in cqw (percent of the slide width) so the
// preview scales like the real slide.
function Frame({
  theme,
  cover,
  children,
  index,
  total,
  deckTitle,
}: FrameProps) {
  return (
    <div
      className={`relative w-full aspect-video rounded-md border overflow-hidden shadow-sm`}
      style={{
        containerType: "inline-size",
        background: hex(cover ? theme.cover : theme.background),
      }}
    >
      {children}
      {!cover && (
        <div
          className={`absolute flex justify-between`}
          style={{
            left: "4.5cqw",
            right: "4.5cqw",
            bottom: "2.2cqw",
            fontSize: "1.1cqw",
            color: hex(theme.muted),
          }}
        >
          <span className={`truncate`}>{deckTitle}</span>
          <span>
            {index} / {total}
          </span>
        </div>
      )}
    </div>
  );
}

function Heading({ theme, title }: { theme: PptTheme; title: string }) {
  return (
    <div
      className={`absolute flex items-center`}
      style={{ left: "4.5cqw", right: "4.5cqw", top: "4cqw" }}
    >
      <div
        style={{
          width: "0.9cqw",
          height: "4.6cqw",
          background: hex(theme.accent),
          marginRight: "1.6cqw",
        }}
      />
      <div
        className={`font-bold truncate`}
        style={{ fontSize: "3.1cqw", color: hex(theme.primary) }}
      >
        {title}
      </div>
    </div>
  );
}

function Bullets({
  items,
  theme,
  size,
}: {
  items: string[];
  theme: PptTheme;
  size: number;
}) {
  return (
    <ul style={{ fontSize: `${size}cqw`, color: hex(theme.text) }}>
      {items.map((item, i) => (
        <li
          key={i}
          className={`flex`}
          style={{ marginBottom: `${size * 0.55}cqw`, lineHeight: 1.35 }}
        >
          <span
            style={{
              color: hex(theme.accent),
              marginRight: `${size * 0.6}cqw`,
            }}
          >
            ●
          </span>
          <span>{item}</span>
        </li>
      ))}
    </ul>
  );
}

function SlideBody({
  slide,
  theme,
  number,
}: {
  slide: PptSlide;
  theme: PptTheme;
  number?: string;
}) {
  switch (slide.layout) {
    case "section":
      return (
        <div
          className={`absolute`}
          style={{ left: "6.8cqw", top: "26cqw", right: "6.8cqw" }}
        >
          <div
            className={`font-bold`}
            style={{
              fontSize: "8cqw",
              color: hex(theme.accent),
              lineHeight: 1,
            }}
          >
            {number}
          </div>
          <div
            className={`font-bold`}
            style={{
              fontSize: "4cqw",
              color: hex(theme.coverText),
              marginTop: "2cqw",
            }}
          >
            {slide.title}
          </div>
        </div>
      );
    case "two_column":
      return (
        <>
          <Heading theme={theme} title={slide.title} />
          <div
            className={`absolute grid grid-cols-2`}
            style={{
              left: "4.5cqw",
              right: "4.5cqw",
              top: "12cqw",
              bottom: "6.5cqw",
              gap: "2.2cqw",
            }}
          >
            {[slide.left, slide.right].map((col, i) => (
              <div
                key={i}
                style={{
                  background: hex(theme.card),
                  borderRadius: "1cqw",
                  padding: "2.4cqw",
                }}
              >
                <div
                  className={`font-bold`}
                  style={{
                    fontSize: "2.2cqw",
                    color: hex(theme.accent),
                    marginBottom: "1.4cqw",
                  }}
                >
                  {col?.heading}
                </div>
                <Bullets
                  items={col?.bullets ?? []}
                  theme={theme}
                  size={1.875}
                />
              </div>
            ))}
          </div>
        </>
      );
    case "stats":
      return (
        <>
          <Heading theme={theme} title={slide.title} />
          <div
            className={`absolute flex`}
            style={{
              left: "4.5cqw",
              right: "4.5cqw",
              top: "16.5cqw",
              height: "25.5cqw",
              gap: "2.2cqw",
            }}
          >
            {(slide.stats ?? []).map((st, i) => (
              <div
                key={i}
                className={`flex-1 flex flex-col items-center text-center`}
                style={{
                  background: hex(theme.card),
                  borderRadius: "1cqw",
                  padding: "3cqw 1.8cqw",
                }}
              >
                <div
                  className={`font-bold`}
                  style={{ fontSize: "4.8cqw", color: hex(theme.accent) }}
                >
                  {st.value}
                </div>
                <div
                  style={{
                    fontSize: "1.875cqw",
                    color: hex(theme.text),
                    marginTop: "1.5cqw",
                  }}
                >
                  {st.label}
                </div>
              </div>
            ))}
          </div>
        </>
      );
    case "timeline": {
      const steps = slide.steps ?? [];
      return (
        <>
          <Heading theme={theme} title={slide.title} />
          <div
            className={`absolute`}
            style={{
              left: "9cqw",
              right: "9cqw",
              top: "24cqw",
              height: "0.3cqw",
              background: hex(theme.accent),
            }}
          />
          <div
            className={`absolute flex justify-between`}
            style={{ left: "4cqw", right: "4cqw", top: "22.5cqw" }}
          >
            {steps.map((st, i) => (
              <div
                key={i}
                className={`flex flex-col items-center text-center`}
                style={{ width: `${92 / steps.length}cqw` }}
              >
                <div
                  style={{
                    width: "3cqw",
                    height: "3cqw",
                    borderRadius: "50%",
                    background: hex(theme.accent),
                    border: `0.4cqw solid ${hex(theme.background)}`,
                  }}
                />
                <div
                  className={`font-bold`}
                  style={{
                    fontSize: "2cqw",
                    color: hex(theme.primary),
                    marginTop: "1.6cqw",
                  }}
                >
                  {st.title}
                </div>
                <div
                  style={{
                    fontSize: "1.67cqw",
                    color: hex(theme.text),
                    marginTop: "0.8cqw",
                    padding: "0 1cqw",
                  }}
                >
                  {st.text}
                </div>
              </div>
            ))}
          </div>
        </>
      );
    }
    case "quote":
      return (
        <div
          className={`absolute inset-0 flex flex-col items-center justify-center text-center`}
          style={{ padding: "0 12cqw" }}
        >
          <div
            className={`absolute font-bold`}
            style={{
              left: "7cqw",
              top: "2cqw",
              fontSize: "15cqw",
              color: hex(theme.accent),
              fontFamily: "Georgia, serif",
            }}
          >
            “
          </div>
          <div
            className={`italic`}
            style={{
              fontSize: "3.2cqw",
              color: hex(theme.primary),
              lineHeight: 1.4,
            }}
          >
            {slide.quote}
          </div>
          {slide.author && (
            <div
              style={{
                fontSize: "1.9cqw",
                color: hex(theme.muted),
                marginTop: "2.5cqw",
              }}
            >
              — {slide.author}
            </div>
          )}
        </div>
      );
    default: {
      const bullets = slide.bullets ?? [];
      return (
        <>
          <Heading theme={theme} title={slide.title} />
          <div
            className={`absolute`}
            style={{ left: "6.8cqw", right: "6.8cqw", top: "13cqw" }}
          >
            <Bullets
              items={bullets}
              theme={theme}
              size={bullets.length > 5 ? 2.08 : bullets.length > 4 ? 2.29 : 2.5}
            />
          </div>
        </>
      );
    }
  }
}

function Deck({ outline, theme }: { outline: PptOutline; theme: PptTheme }) {
  const numbers = useMemo(() => sectionNumbers(outline.slides), [outline]);
  const total = outline.slides.length + 2;
  const frame = { theme, total, deckTitle: outline.title };
  return (
    <div className={`grid grid-cols-1 md:grid-cols-2 gap-4`}>
      <Frame {...frame} index={1} cover>
        <div
          className={`absolute`}
          style={{ left: "6.8cqw", right: "6.8cqw", top: "34cqw" }}
        >
          <div
            style={{
              width: "9cqw",
              height: "0.75cqw",
              background: hex(theme.accent),
              marginBottom: "2cqw",
            }}
          />
          <div
            className={`font-bold`}
            style={{
              fontSize: "4.6cqw",
              color: hex(theme.coverText),
              lineHeight: 1.2,
            }}
          >
            {outline.title}
          </div>
          <div
            style={{
              fontSize: "2.2cqw",
              color: hex(theme.coverText),
              opacity: 0.8,
              marginTop: "1.8cqw",
            }}
          >
            {outline.subtitle}
          </div>
        </div>
      </Frame>
      {outline.slides.map((slide, i) => (
        <Frame
          key={i}
          {...frame}
          index={i + 2}
          cover={slide.layout === "section"}
        >
          <SlideBody slide={slide} theme={theme} number={numbers.get(i)} />
        </Frame>
      ))}
      <Frame {...frame} index={total} cover>
        <div
          className={`absolute inset-0 flex flex-col items-center justify-center`}
        >
          <div
            className={`font-bold`}
            style={{ fontSize: "5cqw", color: hex(theme.coverText) }}
          >
            {outline.closing || "Thank you"}
          </div>
          <div
            style={{
              width: "9cqw",
              height: "0.75cqw",
              background: hex(theme.accent),
              marginTop: "2.5cqw",
            }}
          />
        </div>
      </Frame>
    </div>
  );
}

function Ppt() {
  const { t } = useTranslation();
  const dispatch: AppDispatch = useDispatch();
  const supportModels = useSelector(selectSupportModels);
  const current = useSelector(selectModel);
  const models = useMemo(
    () => supportModels.filter((m) => isChatModel(m.id)),
    [supportModels],
  );

  const saved = useMemo(loadSavedPpt, []);
  const [topic, setTopic] = useState(saved?.topic ?? "");
  const [pages, setPages] = useState("10");
  const [requirements, setRequirements] = useState("");
  const [model, setModel] = useState("");
  const [outline, setOutline] = useState<PptOutline | null>(
    saved?.outline ?? null,
  );
  const [theme, setTheme] = useState(saved?.theme ?? pptThemes[0].id);
  const [loading, setLoading] = useState(false);
  const [downloading, setDownloading] = useState(false);

  const selected =
    model && models.some((m) => m.id === model)
      ? model
      : models.find((m) => m.id === current)?.id ?? models[0]?.id ?? "";
  const n = parseInt(pages) || 0;
  const valid =
    topic.trim() !== "" &&
    selected !== "" &&
    n >= pptMinPages &&
    n <= pptMaxPages;

  const generate = async () => {
    setLoading(true);
    const res = await generatePptOutline({
      model: selected,
      topic: topic.trim(),
      pages: n,
      requirements: requirements.trim(),
    });
    setLoading(false);
    if (res.quota) dispatch(refreshQuota());
    if (!res.status || !res.data) {
      toast.error(t("ppt.failed"), { description: res.error });
      return;
    }
    setOutline(res.data);
    savePpt({ topic: topic.trim(), outline: res.data, theme });
    toast.success(t("ppt.done"), {
      description: res.quota
        ? t("ppt.cost", { quota: res.quota.toFixed(2) })
        : undefined,
    });
  };

  const changeTheme = (id: string) => {
    setTheme(id);
    if (outline) savePpt({ topic, outline, theme: id });
  };

  const download = async () => {
    if (!outline) return;
    setDownloading(true);
    try {
      await buildPptx(outline, theme);
    } catch (e) {
      toast.error(t("ppt.download-failed"), { description: String(e) });
    }
    setDownloading(false);
  };

  return (
    <ScrollArea
      className={`w-full h-full`}
      classNameViewport={`[&>div]:!block`}
    >
      <div
        className={`w-full max-w-5xl mx-auto p-4 md:p-6 flex flex-col gap-4`}
      >
        <div
          className={`w-full border rounded-lg p-4 bg-background flex flex-col gap-4`}
        >
          <div className={`flex flex-row items-center`}>
            <Presentation className={`h-5 w-5 mr-2`} />
            <h2 className={`font-medium text-lg`}>{t("ppt.title")}</h2>
          </div>
          <p className={`text-sm text-muted-foreground -mt-2`}>
            {t("ppt.description")}
          </p>

          <div className={`flex flex-col gap-1.5`}>
            <Label>{t("ppt.topic")}</Label>
            <Input
              value={topic}
              maxLength={300}
              placeholder={t("ppt.topic-placeholder")}
              onChange={(e) => setTopic(e.target.value)}
            />
          </div>
          <div className={`grid grid-cols-1 md:grid-cols-3 gap-3`}>
            <div className={`flex flex-col gap-1.5 md:col-span-2`}>
              <Label>{t("ppt.model")}</Label>
              <Select value={selected} onValueChange={setModel}>
                <SelectTrigger>
                  <SelectValue placeholder={t("ppt.model")} />
                </SelectTrigger>
                <SelectContent>
                  {models.map((m) => (
                    <SelectItem key={m.id} value={m.id}>
                      {m.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div className={`flex flex-col gap-1.5`}>
              <Label>
                {t("ppt.pages", { min: pptMinPages, max: pptMaxPages })}
              </Label>
              <Input
                value={pages}
                inputMode={`numeric`}
                onChange={(e) =>
                  setPages(e.target.value.replace(/\D/g, "").slice(0, 2))
                }
              />
            </div>
          </div>
          <div className={`flex flex-col gap-1.5`}>
            <Label>{t("ppt.requirements")}</Label>
            <Textarea
              rows={3}
              value={requirements}
              maxLength={2000}
              placeholder={t("ppt.requirements-placeholder")}
              onChange={(e) => setRequirements(e.target.value)}
            />
          </div>
          <p className={`text-xs text-muted-foreground`}>{t("ppt.billing")}</p>
          <Button disabled={!valid || loading} onClick={generate}>
            {loading ? (
              <RotateCw className={`h-4 w-4 mr-2 animate-spin`} />
            ) : (
              <Sparkles className={`h-4 w-4 mr-2`} />
            )}
            {loading
              ? t("ppt.generating")
              : outline
              ? t("ppt.regenerate")
              : t("ppt.generate")}
          </Button>
        </div>

        {outline && (
          <div
            className={`w-full border rounded-lg p-4 bg-background flex flex-col gap-4`}
          >
            <div className={`flex flex-col md:flex-row md:items-center gap-3`}>
              <div className={`min-w-0 flex-1`}>
                <h3 className={`font-medium truncate`}>{outline.title}</h3>
                <p className={`text-xs text-muted-foreground`}>
                  {t("ppt.count", { count: outline.slides.length + 2 })}
                </p>
              </div>
              <Button disabled={downloading} onClick={download}>
                <Download className={`h-4 w-4 mr-2`} />
                {t("ppt.download")}
              </Button>
            </div>
            <div className={`flex flex-row flex-wrap gap-2`}>
              {pptThemes.map((th) => (
                <button
                  key={th.id}
                  className={cn(
                    `flex items-center gap-2 rounded-md border px-2.5 py-1.5 text-sm`,
                    theme === th.id && `ring-2 ring-primary`,
                  )}
                  onClick={() => changeTheme(th.id)}
                >
                  <span
                    className={`flex h-4 w-8 overflow-hidden rounded-sm border`}
                  >
                    <span
                      className={`flex-1`}
                      style={{ background: hex(th.cover) }}
                    />
                    <span
                      className={`flex-1`}
                      style={{ background: hex(th.accent) }}
                    />
                    <span
                      className={`flex-1`}
                      style={{ background: hex(th.background) }}
                    />
                  </span>
                  {t(`ppt.theme.${th.id}`)}
                </button>
              ))}
            </div>
            <Deck outline={outline} theme={getPptTheme(theme)} />
          </div>
        )}
      </div>
    </ScrollArea>
  );
}

export default Ppt;
