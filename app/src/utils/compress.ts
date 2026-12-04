// Photos from a phone camera are 3–12 MB (4000×3000 or more). The models
// shrink every picture to about 2000 pixels on the long side anyway (Claude
// 1568, OpenAI 2048, Gemini tiles of 768), so a larger picture only makes
// the upload slow and the conversation heavy, without seeing more. Pictures
// over that size are scaled down here, before they are added to a message;
// small pictures and screenshots are kept as they are.

const MaxSide = 2048;
const KeepBelow = 1.5 * 1024 * 1024; // bytes; smaller pictures are not touched
const Quality = 0.88;

function loadImage(file: File): Promise<HTMLImageElement> {
  return new Promise((resolve, reject) => {
    const url = URL.createObjectURL(file);
    const img = new Image();
    img.onload = () => {
      URL.revokeObjectURL(url);
      resolve(img);
    };
    img.onerror = () => {
      URL.revokeObjectURL(url);
      reject(new Error("cannot read the picture"));
    };
    img.src = url;
  });
}

function canvasToBlob(canvas: HTMLCanvasElement): Promise<Blob | null> {
  return new Promise((resolve) =>
    canvas.toBlob((blob) => resolve(blob), "image/jpeg", Quality),
  );
}

export function isCompressible(file: File): boolean {
  return (
    file.type.startsWith("image/") &&
    !/^image\/(gif|svg\+xml|x-icon|vnd\.microsoft\.icon)$/.test(file.type)
  );
}

// compressImage returns the picture scaled to at most 2048 pixels on the
// long side as a JPEG, or the original file when it is already small, not a
// picture, or cannot be read by the browser (it is then sent as it is).
export async function compressImage(file: File): Promise<File> {
  if (!isCompressible(file)) return file;
  try {
    const img = await loadImage(file);
    const width = img.naturalWidth;
    const height = img.naturalHeight;
    if (!width || !height) return file;
    const long = Math.max(width, height);
    if (long <= MaxSide && file.size <= KeepBelow) return file;

    const scale = Math.min(1, MaxSide / long);
    const canvas = document.createElement("canvas");
    canvas.width = Math.round(width * scale);
    canvas.height = Math.round(height * scale);
    const ctx = canvas.getContext("2d");
    if (!ctx) return file;
    // JPEG has no transparency: transparent parts of a PNG become white
    ctx.fillStyle = "#ffffff";
    ctx.fillRect(0, 0, canvas.width, canvas.height);
    ctx.drawImage(img, 0, 0, canvas.width, canvas.height);

    const blob = await canvasToBlob(canvas);
    if (!blob || blob.size >= file.size) return file;
    const name = file.name.replace(/\.[^.]*$/, "") + ".jpg";
    console.debug(
      `[image] ${file.name}: ${width}x${height} ${(file.size / 1024).toFixed(
        0,
      )} KB -> ${canvas.width}x${canvas.height} ${(blob.size / 1024).toFixed(
        0,
      )} KB`,
    );
    return new File([blob], name, {
      type: "image/jpeg",
      lastModified: Date.now(),
    });
  } catch (e) {
    console.warn("[image] keeping the original picture:", e);
    return file;
  }
}
