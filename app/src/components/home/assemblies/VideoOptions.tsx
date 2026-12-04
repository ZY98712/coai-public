import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useSelector } from "react-redux";
import { Clapperboard } from "lucide-react";

import {
  isVideoModel,
  loadVideoOptions,
  saveVideoOptions,
  VideoOptions as Options,
  videoAspectChoices,
  videoResolutionFactor,
  videoResolutions,
  videoSecondsChoices,
} from "@/conf/video.ts";
import { selectModel, selectSupportModels } from "@/store/chat.ts";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select.tsx";

// The length, resolution and aspect ratio of the next video, shown above the
// input when a video model is selected.
function VideoOptions() {
  const { t } = useTranslation();
  const model = useSelector(selectModel);
  const models = useSelector(selectSupportModels);
  const [options, setOptions] = useState<Options>(loadVideoOptions);

  if (!isVideoModel(model)) return null;

  const resolutions = videoResolutions(model);
  const resolution = resolutions.includes(options.resolution)
    ? options.resolution
    : "720p";
  const update = (patch: Partial<Options>) => {
    const next = { ...options, ...patch };
    setOptions(next);
    saveVideoOptions(next);
  };

  const price = models.find((m) => m.id === model)?.price;
  const estimate =
    price && price.type === "times-billing"
      ? Math.round(
          price.output *
            options.seconds *
            videoResolutionFactor(model, resolution) *
            10,
        ) / 10
      : null;

  const item = (
    label: string,
    value: string,
    values: string[],
    render: (v: string) => string,
    onChange: (v: string) => void,
  ) => (
    <div className={`flex flex-row items-center gap-1.5`}>
      <span className={`text-xs text-muted-foreground whitespace-nowrap`}>
        {label}
      </span>
      <Select value={value} onValueChange={onChange}>
        <SelectTrigger className={`h-7 w-auto min-w-[4.5rem] text-xs px-2`}>
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {values.map((v) => (
            <SelectItem key={v} value={v}>
              {render(v)}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  );

  return (
    <div
      className={`flex flex-row flex-wrap items-center gap-x-3 gap-y-1.5 px-1`}
    >
      <Clapperboard className={`h-4 w-4 text-muted-foreground`} />
      {item(
        t("video.seconds"),
        String(options.seconds),
        videoSecondsChoices.map(String),
        (v) => t("video.seconds-value", { seconds: v }),
        (v) => update({ seconds: parseInt(v) }),
      )}
      {item(
        t("video.resolution"),
        resolution,
        resolutions,
        (v) => v,
        (v) => update({ resolution: v }),
      )}
      {item(
        t("video.aspect"),
        options.aspect,
        videoAspectChoices,
        (v) => t(`video.aspect-${v.replace(":", "-")}`),
        (v) => update({ aspect: v }),
      )}
      {estimate !== null && (
        <span className={`text-xs text-muted-foreground`}>
          {t("video.estimate", { points: estimate })}
        </span>
      )}
    </div>
  );
}

export default VideoOptions;
