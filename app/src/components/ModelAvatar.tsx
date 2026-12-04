import { isUrl } from "@/utils/base.ts";
import { Model } from "@/api/types.tsx";

import { useEffect, useState } from "react";
import { cn } from "@/components/ui/lib/utils.ts";

type ModelAvatarProps = {
  model: Model | { id: string; name: string; avatar?: string };
  className?: string;
  size?: number;
};

type IconModule = typeof import("./modelIcons.ts");

// the provider icons, loaded once for the whole page (19.77)
let icons: IconModule | null = null;
let loadingIcons: Promise<IconModule> | null = null;

export function loadModelIcons(): Promise<IconModule> {
  if (!loadingIcons) {
    loadingIcons = import("./modelIcons.ts").then((m) => (icons = m));
    loadingIcons.catch(() => (loadingIcons = null));
  }
  return loadingIcons;
}

function useModelIcons(): IconModule | null {
  const [, setLoaded] = useState(0);
  useEffect(() => {
    if (!icons)
      loadModelIcons()
        .then(() => setLoaded((n) => n + 1))
        .catch(() => {});
  }, []);
  return icons;
}

// shown for the moment the icons are loading: same size, first letter
function AvatarPlaceholder({
  name,
  size,
  className,
}: {
  name: string;
  size: number;
  className?: string;
}) {
  return (
    <div
      aria-hidden
      style={{
        width: size,
        height: size,
        minWidth: size,
        minHeight: size,
        fontSize: Math.max(10, size * 0.42),
      }}
      className={cn(
        "flex items-center justify-center rounded-full bg-muted text-muted-foreground select-none",
        className,
      )}
    >
      {(name || "?").trim().charAt(0).toUpperCase()}
    </div>
  );
}

function getAvatarType(id: string): string | undefined {
  if (id.includes("gpt-3.5")) return "gpt3";
  if (id.includes("gpt-4") || id.includes("o1")) return "gpt4";
}

function ModelAvatar({ model, className, size }: ModelAvatarProps) {
  const avatarSize = size ?? 42;
  const loaded = useModelIcons();

  if (isUrl(model.avatar ?? "")) {
    return (
      <div
        style={{
          width: avatarSize,
          height: avatarSize,
          minWidth: avatarSize,
          minHeight: avatarSize,
        }}
        className={cn(
          "relative flex items-center justify-center overflow-hidden",
          // using scale to make the avatar smaller
          className?.includes("h-4") && "scale-[0.85]",
          className,
        )}
      >
        <img
          src={model.avatar}
          alt={model.name}
          className="rounded-full object-cover w-full h-full"
          style={{
            transform: className?.includes("h-4") ? "scale(1.15)" : "none",
          }}
        />
      </div>
    );
  }

  // if key is include, return value (reactelement)
  const id = model.id.toLowerCase();
  if (!loaded) {
    return (
      <AvatarPlaceholder
        name={model.name || model.id}
        size={avatarSize}
        className={className}
      />
    );
  }
  const Avatar = loaded.findAvatar(id);

  return (
    <Avatar
      size={avatarSize}
      className={className}
      // @ts-ignore
      type={getAvatarType(id)}
    />
  );
}

export default ModelAvatar;

export type ChannelTypeAvatarProps = {
  type: string;
  size?: number;
  className?: string;
};

export function ChannelTypeAvatar({
  type,
  size,
  className,
}: ChannelTypeAvatarProps) {
  const loaded = useModelIcons();
  if (!loaded) {
    return (
      <AvatarPlaceholder name={type} size={size ?? 42} className={className} />
    );
  }
  const Avatar = loaded.findAvatar(type);

  return <Avatar size={size ?? 42} className={className} />;
}
