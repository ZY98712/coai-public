import { useTranslation } from "react-i18next";
import { FileText, X } from "lucide-react";
import { FileArray } from "@/api/file.ts";
import { isB64Image } from "@/utils/base.ts";

type FileChipsProps = {
  files: FileArray;
  onRemove: (index: number) => void;
};

function size(bytes?: number): string {
  if (!bytes) return "";
  if (bytes < 1024 * 1024) return `${Math.max(1, Math.round(bytes / 1024))} KB`;
  return `${(bytes / 1024 / 1024).toFixed(1)} MB`;
}

// The files that go with the next message, above the input box: pictures
// as small thumbnails, other files as chips with their name and size.
function FileChips({ files, onRemove }: FileChipsProps) {
  const { t } = useTranslation();
  if (files.length === 0) return null;
  return (
    <div className={`file-chips flex flex-row flex-wrap items-end gap-1.5`}>
      {files.map((file, index) =>
        isB64Image(file.content) ? (
          <div
            key={`${file.name}-${index}`}
            className={`file-thumb relative h-16 w-16 shrink-0 overflow-hidden rounded-xl border bg-muted`}
            title={`${file.name} · ${size(file.size)}`}
          >
            <img
              src={file.content}
              alt={file.name}
              className={`h-full w-full object-cover`}
            />
            <button
              className={`absolute right-1 top-1 flex h-5 w-5 items-center justify-center rounded-full bg-black/60 text-white`}
              aria-label={t("file.remove")}
              title={t("file.remove")}
              onClick={() => onRemove(index)}
            >
              <X className={`h-3 w-3`} />
            </button>
          </div>
        ) : (
          <div
            key={`${file.name}-${index}`}
            className={`flex flex-row items-center gap-1.5 max-w-[16rem] rounded-md border bg-background px-2 py-1 text-xs`}
          >
            <FileText
              className={`h-3.5 w-3.5 shrink-0 text-muted-foreground`}
            />
            <span className={`truncate`} title={file.name}>
              {file.name}
            </span>
            {file.data && (
              <span
                className={`shrink-0 rounded bg-primary/10 px-1 text-[10px] text-primary`}
              >
                {t("file.native-tag")}
              </span>
            )}
            <span className={`shrink-0 text-muted-foreground`}>
              {size(file.size)}
            </span>
            <button
              className={`shrink-0 rounded p-0.5 text-muted-foreground hover:text-destructive`}
              aria-label={t("file.remove")}
              title={t("file.remove")}
              onClick={() => onRemove(index)}
            >
              <X className={`h-3 w-3`} />
            </button>
          </div>
        ),
      )}
    </div>
  );
}

export default FileChips;
