import { useTranslation } from "react-i18next";
import { useEffect, useState } from "react";
import { useDispatch, useSelector } from "react-redux";
import { frozenSelector, quotaSelector, refreshQuota } from "@/store/quota.ts";
import { AppDispatch } from "@/store";
import { Cloud, ExternalLink, Gift, Wallet } from "lucide-react";
import { docsEndpoint } from "@/conf/env.ts";
import { Button } from "@/components/ui/button.tsx";
import { toast } from "sonner";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from "@/components/ui/dialog.tsx";
import { Input } from "@/components/ui/input.tsx";
import { useRedeem as redeemCode } from "@/api/redeem.ts";
import { motion } from "framer-motion";
import {
  getPaymentMethods,
  getPlans,
  PaymentMethods,
  Plan,
  planBonus,
  planExtra,
} from "@/payment/request.ts";
import RechargeDialog from "@/routes/wallet/RechargeDialog.tsx";

export default function WalletQuotaBox() {
  const { t } = useTranslation();
  const quota = useSelector(quotaSelector);
  const frozen = useSelector(frozenSelector);
  const [redeemOpen, setRedeemOpen] = useState(false);
  const [rechargeOpen, setRechargeOpen] = useState(false);
  const [methods, setMethods] = useState<PaymentMethods | null>(null);
  const [plans, setPlans] = useState<Plan[]>([]);

  // The top-up button only appears once a payment method is configured.
  useEffect(() => {
    getPaymentMethods().then(setMethods);
    getPlans().then((data) => setPlans(data?.plans ?? []));
  }, []);
  const canRecharge = !!methods && methods.methods.length > 0;

  // The top-up dialog points to the recommended card (or the one with the
  // biggest bonus) when it gives more points for the same money.
  const rate = methods?.points_per_yuan || 10;
  const promoPlan =
    plans.find((p) => p.featured && planBonus(p, rate) > 0) ??
    [...plans].sort((a, b) => planBonus(b, rate) - planBonus(a, rate))[0];
  const promoExtra = promoPlan ? planExtra(promoPlan, rate).points : 0;
  const promo =
    promoPlan && promoExtra > 0 ? { plan: promoPlan, extra: promoExtra } : null;
  const showCards = () => {
    setRechargeOpen(false);
    setTimeout(
      () =>
        document
          .getElementById("monthly-card")
          ?.scrollIntoView({ behavior: "smooth", block: "start" }),
      250,
    );
  };

  const containerVariants = {
    hidden: { opacity: 0 },
    visible: {
      opacity: 1,
      transition: {
        duration: 0.1,
        when: "beforeChildren",
        staggerChildren: 0.1,
      },
    },
  };

  const itemVariants = {
    hidden: { opacity: 0, y: 20 },
    visible: {
      opacity: 1,
      y: 0,
      transition: { duration: 0.5 },
    },
  };

  return (
    <motion.div
      className={`w-full h-fit md:mt-4`}
      id={`quota`}
      variants={containerVariants}
      initial="hidden"
      animate="visible"
    >
      <RedeemComponent open={redeemOpen} onOpenChanged={setRedeemOpen} />
      {canRecharge && methods && (
        <RechargeDialog
          open={rechargeOpen}
          onOpenChange={setRechargeOpen}
          methods={methods}
          promo={promo}
          onPromo={showCards}
        />
      )}
      <motion.div className={`flex flex-col pb-4`} variants={itemVariants}>
        <motion.div className={`dialog-wrapper`} variants={itemVariants}>
          <motion.div className={`buy-interface`} variants={itemVariants}>
            <motion.div
              className={`w-full h-fit mt-0 border rounded-lg p-2.5 bg-background flex flex-col md:flex-row`}
              variants={itemVariants}
            >
              <motion.div
                className="flex flex-col w-full md:w-1/2 p-2.5 pb-4 md:pb-2.5 border-b md:border-r md:border-b-0"
                variants={itemVariants}
              >
                <motion.div
                  className="text-xs text-secondary mb-1"
                  variants={itemVariants}
                >
                  {t("buy.title")}
                </motion.div>
                <motion.div
                  className="text-2xl font-medium mb-1 jetbrains-mono"
                  variants={itemVariants}
                >
                  <Cloud className={`h-4 w-4 mr-1 inline-block`} />
                  {quota.toFixed(2)}
                </motion.div>
                {frozen > 0 && (
                  <div
                    className={`text-xs text-amber-600 dark:text-amber-400 mb-1`}
                  >
                    {t("quota-badge.balance-frozen", {
                      frozen: frozen.toFixed(2),
                    })}
                  </div>
                )}
                <motion.div
                  className={`text-xs text-secondary mt-auto break-all whitespace-pre-wrap`}
                  variants={itemVariants}
                >
                  {t("buy.quota-info")}
                  <a
                    href={docsEndpoint}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="inline-block text-sky-500 hover:text-sky-600"
                  >
                    <ExternalLink className="h-3.5 w-3.5 mr-0.5 ml-1 inline-block" />
                    {t("buy.learn-more")}
                  </a>
                </motion.div>
              </motion.div>

              <motion.div
                className="flex flex-col w-full md:w-1/2 pt-4 md:pt-0 md:pl-2"
                variants={itemVariants}
              >
                <motion.div
                  className={`flex flex-col items-center justify-center h-full`}
                  variants={itemVariants}
                >
                  <motion.div
                    className="flex flex-col space-y-2 w-full px-1"
                    variants={itemVariants}
                  >
                    {canRecharge && (
                      <Button
                        className="w-full"
                        onClick={() => setRechargeOpen(true)}
                      >
                        <Wallet className="h-4 w-4 mr-2" />
                        {t("pay.recharge")}
                      </Button>
                    )}
                    <Button
                      variant="outline"
                      className="w-full transition-all hover:bg-secondary"
                      onClick={() => setRedeemOpen(true)}
                    >
                      <Gift className="h-4 w-4 mr-2" />
                      {t("buy.redeem-title")}
                    </Button>
                  </motion.div>
                </motion.div>
              </motion.div>
            </motion.div>
          </motion.div>
        </motion.div>
      </motion.div>
    </motion.div>
  );
}

type RedeemComponentProps = {
  open: boolean;
  onOpenChanged: (open: boolean) => void;
};

function RedeemComponent({ open, onOpenChanged }: RedeemComponentProps) {
  const { t } = useTranslation();
  const [redeem, setRedeem] = useState("");
  const dispatch: AppDispatch = useDispatch();

  const doRedeemAction = async () => {
    if (redeem.trim() === "") return;
    const res = await redeemCode(redeem.trim());
    if (res.status) {
      toast.success(t("buy.exchange-success"), {
        description: t("buy.exchange-success-prompt", {
          amount: res.quota,
        }),
      });
      setRedeem("");
      dispatch(refreshQuota());
      onOpenChanged(false);
    } else {
      toast.error(t("buy.exchange-failed"), {
        description: t("buy.exchange-failed-prompt", {
          reason: res.error,
        }),
      });
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChanged}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("buy.redeem-title")}</DialogTitle>
          <DialogDescription>{t("buy.redeem-description")}</DialogDescription>
        </DialogHeader>
        <div className={`w-full h-fit relative`}>
          <Gift
            className={`h-4 w-4 text-muted-foreground absolute left-3 top-1/2 -translate-y-1/2`}
          />
          <Input
            className={`redeem-input flex-grow text-center pl-10`}
            placeholder={t("buy.redeem-placeholder")}
            value={redeem}
            onChange={(e) => setRedeem(e.target.value)}
          />
        </div>
        <DialogFooter>
          <Button
            variant="outline"
            unClickable
            onClick={() => onOpenChanged(false)}
          >
            {t("cancel")}
          </Button>
          <Button
            unClickable
            disabled={redeem.trim() === ""}
            loading={true}
            onClick={doRedeemAction}
          >
            {t("buy.redeem")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
