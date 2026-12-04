import { useDispatch, useSelector } from "react-redux";
import { useTranslation } from "react-i18next";
import { Clapperboard, ImageIcon, MessageCircle } from "lucide-react";
import { selectModel, selectSupportModels, setModel } from "@/store/chat.ts";
import {
  isGenerationModel,
  isImageModel,
  lastChatModelKey,
} from "@/conf/generation.ts";
import { getMemory } from "@/utils/memory.ts";
import { Button } from "@/components/ui/button.tsx";

// GenerationNotice says, above the input, that the selected model draws
// pictures (or makes videos) instead of answering, and offers the way back
// to a text model. Opening a conversation selects the model it last used,
// so users can land on an image model without noticing.
function GenerationNotice() {
  const { t } = useTranslation();
  const dispatch = useDispatch();
  const model = useSelector(selectModel);
  const models = useSelector(selectSupportModels);

  if (!isGenerationModel(model)) return null;

  const image = isImageModel(model);
  const name = models.find((m) => m.id === model)?.name || model;
  const remembered = getMemory(lastChatModelKey);
  const chatModels = models.filter((m) => !isGenerationModel(m.id));
  const back =
    chatModels.find((m) => m.id === remembered) ??
    chatModels.find((m) => m.default) ??
    chatModels[0];

  return (
    <div
      className={`flex flex-row flex-wrap items-center gap-x-2 gap-y-1.5 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-1.5 text-xs text-amber-800 dark:text-amber-200`}
    >
      {image ? (
        <ImageIcon className={`h-3.5 w-3.5 shrink-0`} />
      ) : (
        <Clapperboard className={`h-3.5 w-3.5 shrink-0`} />
      )}
      <span className={`flex-1 min-w-[12rem]`}>
        {t(image ? "generation.image-notice" : "generation.video-notice", {
          name,
        })}
      </span>
      {back && (
        <Button
          variant={`outline`}
          size={`default-xs`}
          className={`h-6 shrink-0`}
          onClick={() => dispatch(setModel(back.id))}
        >
          <MessageCircle className={`h-3.5 w-3.5 mr-1`} />
          {t("generation.back", { name: back.name || back.id })}
        </Button>
      )}
    </div>
  );
}

export default GenerationNotice;
