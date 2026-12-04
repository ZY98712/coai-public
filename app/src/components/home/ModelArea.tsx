import SelectGroup, {
  GroupSelectItem,
  SelectItemProps,
} from "@/components/SelectGroup.tsx";
import {
  selectModel,
  selectModelList,
  selectSupportModels,
  setModel,
} from "@/store/chat.ts";
import { useTranslation } from "react-i18next";
import { useDispatch, useSelector } from "react-redux";
import { selectAuthenticated } from "@/store/auth.ts";
import { Model, Plans } from "@/api/types.tsx";
import { modelEvent } from "@/events/model.ts";
import { levelSelector } from "@/store/subscription.ts";
import { teenagerSelector } from "@/store/package.ts";
import { useMemo } from "react";
import {
  CloudOff,
  Gem,
  Sparkles,
  Kanban,
  Award,
  EyeIcon,
  Globe,
  DollarSign,
  Github,
  Image,
  Bolt,
  Snail,
  Cpu,
  Zap,
  Shuffle,
  ChevronDown,
} from "lucide-react";
import { AUTO_MODEL } from "@/conf/model.ts";
import { splitByVendor } from "@/conf/vendor.ts";
import { goAuth } from "@/utils/app.ts";
import { includingModelFromPlan } from "@/conf/subscription.tsx";
import { subscriptionDataSelector } from "@/store/globals.ts";
import router from "@/router.tsx";
import ModelAvatar from "@/components/ModelAvatar.tsx";
import {
  NativeSelectTrigger,
  Select,
  SelectContent,
  SelectItem,
  SelectGroup as SelectGroupUI,
  SelectLabel,
  SelectSeparator,
} from "@/components/ui/select.tsx";
import Icon from "@/components/utils/Icon.tsx";
import { toast } from "sonner";
import { cn } from "@/components/ui/lib/utils.ts";
import { ModelHealth, useModelStatus } from "@/api/model-status.ts";

const tagIcons: { [key: string]: React.ReactNode } = {
  official: <Award />,
  "multi-modal": <EyeIcon />,
  web: <Globe />,
  "high-quality": <Sparkles />,
  "high-price": <DollarSign />,
  "open-source": <Github />,
  "image-generation": <Image />,
  fast: <Bolt />,
  unstable: <Snail />,
  "high-context": <Cpu />,
  free: <Zap />,
};

const notDisplayTags = ["official", "fast", "unstable", "free"];

function GetModel(models: Model[], name: string): Model {
  return models.find((model) => model.id === name) as Model;
}

type ModelSelectorProps = {
  side?: "left" | "right" | "top" | "bottom";
};

function formatModel(
  data: Plans,
  model: Model,
  level: number,
  t: (key: string) => string,
  health?: ModelHealth,
) {
  let badge = [];
  if (model.free) {
    badge.push({
      variant: "default",
      icon: <CloudOff className={`h-3 w-3`} />,
      tooltip: t("tag.free"),
    });
  } else if (includingModelFromPlan(data, level, model.id)) {
    badge.push({
      variant: "gold",
      icon: <Gem className={`h-3 w-3`} />,
      tooltip: t("tag.badges.plan-included"),
    });
  }

  const tags = model.tag || [];
  tags.forEach((tag) => {
    if (tagIcons[tag] && !notDisplayTags.includes(tag)) {
      badge.push({
        variant: tag,
        icon: <Icon icon={tagIcons[tag]} className={`h-3 w-3`} />,
        tooltip: t(`tag.${tag}`),
      });
    }
  });

  return {
    name: model.id,
    value: model.name,
    badge: badge.length > 0 ? badge : undefined,
    icon: <ModelAvatar size={24} model={model} />,
    note: health
      ? {
          text: t(`model-status.${health}`),
          tone: health === "down" ? "red" : "amber",
          tooltip: t(`model-status.${health}-tip`),
        }
      : undefined,
  } as SelectItemProps;
}

export default function ModelFinder(props: ModelSelectorProps) {
  const { t } = useTranslation();
  const dispatch = useDispatch();

  const model = useSelector(selectModel);
  const auth = useSelector(selectAuthenticated);
  const level = useSelector(levelSelector);
  const student = useSelector(teenagerSelector);
  const list = useSelector(selectModelList);

  const supportModels = useSelector(selectSupportModels);
  const modelList = useSelector(selectModelList);
  const subscriptionData = useSelector(subscriptionDataSelector);
  const health = useModelStatus();

  modelEvent.bind((target: string) => {
    if (supportModels.find((m) => m.id === target)) {
      if (model === target) return;
      console.debug(`[chat] toggle model from event: ${target}`);
      dispatch(setModel(target));
    }
  });

  const models = useMemo(() => {
    const raw = list.length
      ? supportModels.filter((model) => list.includes(model.id))
      : supportModels.filter((model) => model.default);

    if (raw.length === 0)
      raw.push({
        name: "default",
        id: "default",
      } as Model);

    return raw.map((model) =>
      formatModel(subscriptionData, model, level, t, health[model.id]),
    );
  }, [supportModels, subscriptionData, level, student, modelList, t, health]);

  const current = useMemo((): SelectItemProps => {
    const raw = models.find((item) => item.name === model);
    return raw || models[0];
  }, [models, model, supportModels, modelList]);

  return (
    <SelectGroup
      current={current}
      list={models}
      maxElements={3}
      side={props.side}
      classNameMobile={`model-select-group`}
      selectGroupTop={{
        icon: <Sparkles size={16} />,
        name: "market",
        value: t("market.model"),
      }}
      onChange={(value: string) => {
        if (value === "market") {
          router.navigate("/model");
          return;
        }
        const model = GetModel(supportModels, value);
        console.debug(`[model] select model: ${model.name} (id: ${model.id})`);

        if (!auth && model.auth) {
          toast(t("login-require"), {
            action: {
              label: t("login"),
              onClick: goAuth,
            },
          });
          return;
        }
        dispatch(setModel(value));
      }}
    />
  );
}

// useChooseModel switches the chat to a model picked in a list ("market"
// opens the model page, AUTO_MODEL turns on automatic choice); false when
// the model needs an account the visitor does not have.
export function useChooseModel() {
  const { t } = useTranslation();
  const dispatch = useDispatch();
  const auth = useSelector(selectAuthenticated);
  const supportModels = useSelector(selectSupportModels);

  return (value: string): boolean => {
    if (value === "market") {
      router.navigate("/model");
      return true;
    }
    const login = () =>
      toast(t("login-require"), {
        action: { label: t("login"), onClick: goAuth },
      });
    if (value === AUTO_MODEL) {
      if (!auth) {
        login();
        return false;
      }
      toast.info(t("auto.picked"), {
        description: t("auto.picked-desc"),
        duration: 8000,
      });
      dispatch(setModel(AUTO_MODEL));
      return true;
    }
    const model = GetModel(supportModels, value);
    if (!model) return false;
    console.debug(`[model] select model: ${model.name} (id: ${model.id})`);
    if (!auth && model.auth) {
      login();
      return false;
    }
    dispatch(setModel(value));
    return true;
  };
}

// ModelArea is the model picker in the chat input on a computer (className
// styles the button). Phones use MobileModelPicker instead.
export function ModelArea({ className }: { className?: string } = {}) {
  const { t } = useTranslation();
  const dispatch = useDispatch();
  const choose = useChooseModel();

  const model = useSelector(selectModel);
  const level = useSelector(levelSelector);
  const student = useSelector(teenagerSelector);

  const supportModels = useSelector(selectSupportModels);
  const modelList = useSelector(selectModelList);
  const subscriptionData = useSelector(subscriptionDataSelector);
  const health = useModelStatus();

  modelEvent.bind((target: string) => {
    if (supportModels.find((m) => m.id === target)) {
      if (model === target) return;
      console.debug(`[chat] toggle model from event: ${target}`);
      dispatch(setModel(target));
    }
  });

  const models = useMemo(() => {
    const raw =
      supportModels.length > 0
        ? supportModels
        : [
            {
              name: "default",
              id: "default",
            } as Model,
          ];

    return raw.map((model) =>
      formatModel(subscriptionData, model, level, t, health[model.id]),
    );
  }, [supportModels, subscriptionData, level, student, modelList, t, health]);

  const starredModels = useMemo(() => {
    return models.filter((model) => modelList.includes(model.name));
  }, [models, modelList]);

  const unstarredModels = useMemo(() => {
    return models.filter((model) => !modelList.includes(model.name));
  }, [models, modelList]);

  const showStarred = starredModels.length > 0;

  // the rest, one labelled section per company
  const vendorSections = useMemo(
    () => splitByVendor(unstarredModels, (model) => model.name),
    [unstarredModels],
  );

  const autoItem: SelectItemProps = {
    name: AUTO_MODEL,
    value: t("auto.name"),
    icon: (
      <Shuffle
        className={`h-6 w-6 p-1 rounded-full bg-violet-500/10 text-violet-500`}
      />
    ),
  };

  const current = useMemo((): SelectItemProps => {
    if (model === AUTO_MODEL) return autoItem;
    const raw = models.find((item) => item.name === model);
    return raw || models[0];
  }, [models, model, supportModels, modelList, t]);

  return (
    <Select
      value={current.name}
      onValueChange={(value: string) => {
        choose(value);
      }}
    >
      <NativeSelectTrigger
        className={cn("model-chip", className)}
        title={t("model")}
      >
        <Icon icon={current.icon} className={`h-4 w-4 shrink-0`} />
        <span className={`model-chip-name`}>{current.value}</span>
        {health[current.name] && (
          <span
            title={t(`model-status.${health[current.name]}-tip`)}
            className={cn(
              "h-1.5 w-1.5 shrink-0 rounded-full",
              health[current.name] === "down" ? "bg-red-500" : "bg-amber-500",
            )}
          />
        )}
        <ChevronDown className={`h-3 w-3 shrink-0 opacity-60`} />
      </NativeSelectTrigger>
      <SelectContent>
        <SelectGroupUI>
          <SelectLabel>{t("market.title")}</SelectLabel>
          <SelectItem value="market">
            <GroupSelectItem
              icon={
                <Kanban
                  className={`h-6 w-6 p-1 rounded-full bg-amber-500/10 text-amber-500`}
                />
              }
              name="market"
              value={t("market.model")}
            />
          </SelectItem>
        </SelectGroupUI>
        <SelectSeparator />
        <SelectGroupUI>
          <SelectLabel>{t("auto.group")}</SelectLabel>
          <SelectItem value={AUTO_MODEL}>
            <GroupSelectItem {...autoItem} />
          </SelectItem>
        </SelectGroupUI>
        <SelectSeparator />

        {showStarred && (
          <>
            <SelectGroupUI>
              <SelectLabel>{t("starred")}</SelectLabel>
              {starredModels.map((model, idx) => (
                <SelectItem key={idx} value={model.name}>
                  <GroupSelectItem {...model} />
                </SelectItem>
              ))}
            </SelectGroupUI>
            <SelectSeparator />
          </>
        )}

        {vendorSections.map((section, idx) => (
          <SelectGroupUI key={section.key}>
            {(section.label || idx === 0 || vendorSections[idx - 1].label) && (
              <SelectLabel>{section.label || t("vendor-other")}</SelectLabel>
            )}
            {section.items.map((model) => (
              <SelectItem key={model.name} value={model.name}>
                <GroupSelectItem {...model} />
              </SelectItem>
            ))}
          </SelectGroupUI>
        ))}
      </SelectContent>
    </Select>
  );
}
