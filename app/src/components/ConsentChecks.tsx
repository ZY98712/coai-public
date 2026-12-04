import { useTranslation } from "react-i18next";
import { Checkbox } from "@/components/ui/checkbox.tsx";

// The two ticks of sign-up and of the privacy dialog (19.58): the terms and
// privacy policy, and separately the transfer of what the user sends to AI
// providers abroad (the personal information protection law asks for a
// separate consent for that).

type ConsentChecksProps = {
  terms: boolean;
  setTerms: (value: boolean) => void;
  crossBorder: boolean;
  setCrossBorder: (value: boolean) => void;
};

function ConsentChecks({
  terms,
  setTerms,
  crossBorder,
  setCrossBorder,
}: ConsentChecksProps) {
  const { t } = useTranslation();
  const link = (href: string, label: string) => (
    <a
      className={`underline underline-offset-4`}
      href={href}
      target={`_blank`}
      rel={`noreferrer`}
      onClick={(e) => e.stopPropagation()}
    >
      {label}
    </a>
  );
  return (
    <div className={`flex flex-col gap-2.5 text-left text-xs leading-5`}>
      <label className={`flex cursor-pointer flex-row items-start gap-2`}>
        <Checkbox
          className={`mt-0.5`}
          checked={terms}
          onCheckedChange={(v) => setTerms(v === true)}
        />
        <span>
          {t("privacy.agree-prefix")}
          {link("/terms.html", t("auth.terms"))}
          {t("privacy.and")}
          {link("/privacy.html", t("privacy.policy"))}
          {t("privacy.agree-suffix")}
        </span>
      </label>
      <label className={`flex cursor-pointer flex-row items-start gap-2`}>
        <Checkbox
          className={`mt-0.5`}
          checked={crossBorder}
          onCheckedChange={(v) => setCrossBorder(v === true)}
        />
        <span>{t("privacy.agree-cross-border")}</span>
      </label>
    </div>
  );
}

export default ConsentChecks;
