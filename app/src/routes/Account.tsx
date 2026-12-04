import "@/assets/pages/package.less";
import { ScrollArea } from "@/components/ui/scroll-area.tsx";
import React from "react";
import Avatar from "@/components/Avatar.tsx";
import { useDispatch, useSelector } from "react-redux";
import { logout, selectAuthenticated, selectUsername } from "@/store/auth.ts";
import { Badge } from "@/components/ui/badge.tsx";
import { useClipboard } from "@/utils/dom.ts";
import { useGroup } from "@/utils/groups.ts";
import { useTranslation } from "react-i18next";
import {
  Brain,
  Clock,
  Cloud,
  CloudRain,
  ExternalLink,
  HandIcon,
  HelpCircle,
  KeyRound,
  ReceiptText,
  Share2,
  Trash2,
  Undo2,
  UserRoundCog,
  UserRoundIcon,
  PiggyBank,
  BookOpen,
  ShieldCheck,
  Mail,
  Route,
  MessageSquareX,
} from "lucide-react";
import { Button } from "@/components/ui/button.tsx";
import { useEffectAsync } from "@/utils/hook.ts";
import { getUserInfo, initialUserInfo, UserInfo } from "@/api/auth.ts";
import { withNotify } from "@/api/common.ts";
import { goAuth } from "@/utils/app.ts";
import router from "@/router.tsx";
import { frozenSelector, quotaSelector } from "@/store/quota.ts";
import { getSharedLink, SharingPreviewForm } from "@/api/sharing.ts";
import { openWindow } from "@/utils/device.ts";
import { dataSelector, deleteData, syncData } from "@/store/sharing.ts";
import { DeeptrainOnly } from "@/conf/deeptrain.tsx";
import { deeptrainEndpoint } from "@/conf/env.ts";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from "@/components/ui/alert-dialog.tsx";
import { toast } from "sonner";
import Emoji from "@/components/Emoji";
import UsageLog from "@/components/home/UsageLog.tsx";
import MemoryManager from "@/components/home/MemoryManager.tsx";
import SavingManager from "@/components/home/SavingManager.tsx";
import { KnowledgePanel } from "@/components/home/KnowledgeManager.tsx";
import AccountCard from "@/components/home/AccountCard.tsx";
import DeleteAccount from "@/components/home/DeleteAccount.tsx";
import ConversationDataSettings from "@/components/home/ConversationDataSettings.tsx";
import TwoFactorCard from "@/components/TwoFactorCard.tsx";
import NoticeSettings from "@/components/home/NoticeSettings.tsx";
import BackupRouteSettings from "@/components/home/BackupRouteSettings.tsx";
import { useServerTime } from "@/utils/time.ts";

type ShareContentProps = {
  data: SharingPreviewForm[];
};

function ShareContent({ data }: ShareContentProps) {
  const { t } = useTranslation();
  const dispatch = useDispatch();

  const { format: serverTime } = useServerTime();
  const formatTime = (timestamp: string) =>
    serverTime(timestamp, { year: false, seconds: false });

  return (
    <div className="space-y-3 pt-2 pb-6">
      {data.map((row) => (
        <div
          key={row.conversation_id}
          onClick={() => openWindow(getSharedLink(row.hash), "_blank")}
          className="flex items-center justify-between w-full border border-input p-4 rounded-lg hover:bg-muted/20 duration-200 cursor-pointer transition-colors"
        >
          <div className="flex-grow mr-4">
            <div className="flex items-center mb-1">
              <h3 className="text-sm font-medium line-clamp-1">{row.name}</h3>
            </div>
            <div className="flex items-center text-xs text-muted-foreground">
              <Clock className="h-3 w-3 mr-1" />
              {formatTime(row.time)}
            </div>
          </div>
          <AlertDialog>
            <AlertDialogTrigger asChild>
              <Button
                variant="light-destructive"
                size="icon"
                onClick={(e) => e.stopPropagation()}
              >
                <Trash2 className="h-4 w-4" />
              </Button>
            </AlertDialogTrigger>
            <AlertDialogContent>
              <AlertDialogHeader>
                <AlertDialogTitle>{t("account.share-delete")}</AlertDialogTitle>
                <AlertDialogDescription>
                  {t("account.share-delete-description")}
                </AlertDialogDescription>
              </AlertDialogHeader>
              <AlertDialogFooter>
                <AlertDialogCancel>{t("cancel")}</AlertDialogCancel>
                <AlertDialogAction
                  onClick={(e) => {
                    e.stopPropagation();
                    deleteData(dispatch, row.hash);
                  }}
                >
                  {t("confirm")}
                </AlertDialogAction>
              </AlertDialogFooter>
            </AlertDialogContent>
          </AlertDialog>
        </div>
      ))}
    </div>
  );
}

function Account() {
  const { t } = useTranslation();
  const dispatch = useDispatch();
  const username = useSelector(selectUsername);
  const auth = useSelector(selectAuthenticated);
  const quota = useSelector(quotaSelector);
  const frozen = useSelector(frozenSelector);
  const copy = useClipboard();
  const group = useGroup(true);

  const [info, setInfo] = React.useState<UserInfo>({
    ...initialUserInfo,
  });

  const sharingData = useSelector(dataSelector);

  useEffectAsync(async () => {
    if (auth) {
      if (sharingData.length > 0) return;
      const resp = await syncData(dispatch);
      if (resp) {
        toast.error(t("share.sync-error"), {
          description: resp,
        });
      }
    }
  }, [auth]);

  const updateUserInfo = async () => {
    if (!auth) {
      return;
    }

    const resp = await getUserInfo();
    console.log(`[account api] get user info:`, resp);
    withNotify(t, resp);

    if (resp.status) {
      setInfo(resp.data);
    }
  };
  useEffectAsync(updateUserInfo, [auth]);

  return (
    <ScrollArea
      className={`relative w-full h-full flex flex-col bg-background`}
      // Radix renders the viewport content as display:table, which grows to
      // the widest child (the usage table) and cuts the page off on phones.
      classNameViewport={`[&>div]:!block`}
    >
      <div
        className={`px-4 py-6 md:py-12 lg:py-16 h-full flex flex-col w-full max-w-3xl mx-auto space-y-4`}
      >
        <AccountCard
          icon={<UserRoundIcon />}
          title={"account.my-account"}
          description={t("account.my-account-description")}
          footer={
            !auth ? (
              <Button
                classNameWrapper={`ml-auto`}
                className={`flex flex-row items-center`}
                onClick={goAuth}
              >
                <HandIcon className={`h-4 w-4 mr-1.5`} />
                {t("login")}
              </Button>
            ) : (
              <Button
                classNameWrapper={`ml-auto`}
                className={`flex flex-row items-center`}
                onClick={() => dispatch(logout())}
              >
                <Undo2 className={`h-4 w-4 mr-1.5`} />
                {t("logout")}
              </Button>
            )
          }
        >
          <div className="flex flex-col space-y-4">
            <div className="flex items-center space-x-4">
              <Avatar
                username={username}
                className="w-16 h-16 shrink-0 shadow text-lg rounded-full"
              />
              <div className="flex flex-row w-full">
                <div className="flex flex-col w-fit">
                  <p
                    className="text-xl font-semibold cursor-pointer select-none"
                    onClick={() => copy(username)}
                  >
                    {auth ? username : t("anonymous")}
                  </p>
                  <p className="text-sm text-muted-foreground">#{info.id}</p>
                </div>
              </div>
            </div>

            <div className="flex flex-wrap gap-2">
              <Badge className="px-3 py-1 text-sm font-medium">
                {t(`admin.channels.groups.${group}`)}
              </Badge>
              <Badge
                variant="outline"
                className="px-3 py-1 text-sm font-medium"
              >
                {t(`account.registerDays`, {
                  days: Math.ceil(info.register_days),
                })}
              </Badge>
            </div>
          </div>
          <div className="mt-6 grid grid-cols-1 md:grid-cols-2 gap-4">
            <div className="bg-card shadow-sm rounded-lg p-4 transition-all border">
              <div className="flex items-center justify-between mb-2">
                <span className="text-sm font-medium text-muted-foreground">
                  {t("account.current-quota")}
                </span>
                <Cloud className="w-10 h-10 p-2 rounded-lg bg-muted/40 text-secondary stroke-[1]" />
              </div>
              <p className="text-md">{quota.toFixed(2)}</p>
              {frozen > 0 && (
                <p
                  className={`text-xs text-amber-600 dark:text-amber-400 mt-1`}
                >
                  {t("quota-badge.balance-frozen", {
                    frozen: frozen.toFixed(2),
                  })}
                </p>
              )}
            </div>
            <div className="bg-card shadow-sm rounded-lg p-4 transition-all border">
              <div className="flex items-center justify-between mb-2">
                <span className="text-sm font-medium text-muted-foreground">
                  {t("account.used-quota")}
                </span>
                <CloudRain className="w-10 h-10 p-2 rounded-lg bg-muted/40 text-secondary stroke-[1]" />
              </div>
              <p className="text-md">{info.used_quota.toFixed(2)}</p>
            </div>
          </div>
        </AccountCard>
        <DeeptrainOnly>
          <AccountCard
            title={"account.deeptrain"}
            description={t("account.deeptrain-description")}
            icon={<UserRoundCog />}
            footer={
              auth ? (
                <Button
                  className={`flex flex-row items-center`}
                  classNameWrapper={`ml-auto`}
                  onClick={() => openWindow(`${deeptrainEndpoint}/home`)}
                >
                  <ExternalLink className={`h-4 w-4 mr-1.5`} />
                  {t("manage")}
                </Button>
              ) : (
                <Button classNameWrapper={`ml-auto`} onClick={goAuth}>
                  <HandIcon className={`h-4 w-4 mr-1.5`} />
                  {t("login")}
                </Button>
              )
            }
          >
            <div className={`flex flex-row items-center space-x-2`}>
              <img
                src={`${deeptrainEndpoint}/favicon.ico`}
                alt={``}
                className={`w-12 h-12 select-none cursor-pointer`}
                onClick={() => openWindow(`${deeptrainEndpoint}/home`)}
              />
              <div className={`inline-flex flex-col`}>
                <p className={`text-common text-sm font-bold`}>DeepTrain SSO</p>
                <p className={`text-secondary text-xs`}>
                  {t("account.deeptrain-description")}
                </p>
              </div>
            </div>
          </AccountCard>
        </DeeptrainOnly>
        {auth && (
          <AccountCard
            title={"memory.title"}
            description={t("memory.cardDescription")}
            icon={<Brain />}
          >
            <MemoryManager />
          </AccountCard>
        )}
        {auth && (
          <AccountCard
            title={"saving.title"}
            description={t("saving.cardDescription")}
            icon={<PiggyBank />}
          >
            <SavingManager />
          </AccountCard>
        )}
        {auth && (
          <AccountCard
            title={"knowledge.title"}
            description={t("knowledge.cardDescription")}
            icon={<BookOpen />}
          >
            <KnowledgePanel />
          </AccountCard>
        )}
        {auth && (
          <AccountCard
            title={"account-api.title"}
            description={t("account-api.description")}
            icon={<KeyRound />}
          >
            <Button
              className={`w-full sm:w-auto`}
              onClick={() => router.navigate("/key")}
            >
              <KeyRound className={`h-4 w-4 mr-1.5`} />
              {t("account-api.go")}
            </Button>
          </AccountCard>
        )}
        {auth && (
          <AccountCard
            title={"usage.title"}
            description={t("usage.cardDescription")}
            icon={<ReceiptText />}
          >
            <UsageLog />
          </AccountCard>
        )}
        <AccountCard
          icon={<Share2 />}
          title={"share.manage"}
          description={t("account.share-description")}
          className={`bg-background px-1`}
        >
          {sharingData.length > 0 ? (
            <ScrollArea className={`h-48 md:h-64 px-4`}>
              <div className={`w-full`}>
                <ShareContent data={sharingData} />
              </div>
            </ScrollArea>
          ) : (
            <div
              className={`flex flex-col items-center text-sm select-none py-8`}
            >
              <Emoji
                emoji={`1f4c2`}
                className="w-12 h-12 p-2 rounded-md bg-muted/80 mb-4"
              />
              <p>{t("share.empty")}</p>

              <p
                className={`flex flex-row items-center text-xs text-secondary mt-1.5`}
              >
                <HelpCircle className={`h-3 w-3 mr-1`} />
                {t("share.share-tip")}
              </p>
            </div>
          )}
        </AccountCard>
        {auth && (
          <AccountCard
            title={"twofa.title"}
            description={t("twofa.description")}
            icon={<ShieldCheck />}
          >
            <div className={`px-1`}>
              <TwoFactorCard />
            </div>
          </AccountCard>
        )}
        {auth && (
          <AccountCard
            title={"backup-route.title"}
            description={t("backup-route.description")}
            icon={<Route />}
          >
            <BackupRouteSettings />
          </AccountCard>
        )}
        {auth && (
          <AccountCard
            title={"notice.title"}
            description={t("notice.description")}
            icon={<Mail />}
          >
            <NoticeSettings />
          </AccountCard>
        )}
        {auth && (
          <AccountCard
            title={"data-settings.title"}
            description={t("data-settings.description")}
            icon={<MessageSquareX />}
          >
            <ConversationDataSettings />
          </AccountCard>
        )}
        {auth && <DeleteAccount />}
      </div>
    </ScrollArea>
  );
}

export default Account;
