import { tokenField } from "@/conf/bootstrap.ts";
import { useEffect, useReducer, useRef, useState } from "react";
import { useLocation } from "react-router-dom";
import { UserPlus } from "lucide-react";
import Loader from "@/components/Loader.tsx";
import "@/assets/pages/auth.less";
import { validateToken } from "@/store/auth.ts";
import { useDispatch, useSelector } from "react-redux";
import { infoRegisterQuotaSelector } from "@/store/info.ts";
import router from "@/router.tsx";
import { useTranslation } from "react-i18next";
import { getQueryParam } from "@/utils/path.ts";
import { setMemory } from "@/utils/memory.ts";
import { appLogo, appName, useDeeptrain } from "@/conf/env.ts";
import { Card, CardContent } from "@/components/ui/card.tsx";
import { goAuth } from "@/utils/app.ts";
import { Label } from "@/components/ui/label.tsx";
import { Input } from "@/components/ui/input.tsx";
import Require, { LengthRangeRequired } from "@/components/Require.tsx";
import { Button } from "@/components/ui/button.tsx";
import {
  formReducer,
  isTextInRange,
  isByteLengthInRange,
} from "@/utils/form.ts";
import { doLogin, LoginForm } from "@/api/auth.ts";
import { loginTwoFactor } from "@/api/twofa.ts";
import { getErrorMessage, isEnter } from "@/utils/base.ts";
import { ScrollArea } from "@/components/ui/scroll-area.tsx";
import { toast } from "sonner";

function DeepAuth() {
  const { t } = useTranslation();
  const dispatch = useDispatch();
  const token = getQueryParam("token").trim();

  useEffect(() => {
    if (!token.length) {
      toast.warning(t("invalid-token"), {
        description: t("invalid-token-prompt"),
        action: {
          label: t("try-again"),
          onClick: goAuth,
        },
      });

      setTimeout(goAuth, 2500);
      return;
    }

    setMemory(tokenField, token);

    doLogin({ token })
      .then((data) => {
        if (!data.status) {
          toast.error(t("login-failed"), {
            description: t("login-failed-prompt", { reason: data.error }),
            action: {
              label: t("try-again"),
              onClick: goAuth,
            },
          });
        } else
          validateToken(dispatch, data.token, async () => {
            toast.success(t("login-success"), {
              description: t("login-success-prompt"),
            });

            await router.navigate("/");
          });
      })
      .catch((err) => {
        console.debug(err);

        toast.error(t("server-error"), {
          description: `${t("server-error-prompt")}\n${err.message}`,
          action: {
            label: t("try-again"),
            onClick: goAuth,
          },
        });
      });
  }, []);

  return (
    <div className={`auth`}>
      <Loader prompt={t("login")} />
    </div>
  );
}

function Login() {
  const { t } = useTranslation();
  const gift = useSelector(infoRegisterQuotaSelector);
  const globalDispatch = useDispatch();
  // Set when a page that needs an account sent the visitor here; they go
  // back to it after signing in.
  const location = useLocation();
  const from = (location.state as { from?: string } | null)?.from;
  const back = from && from !== "/login" && from !== "/register" ? from : "/";
  const [form, dispatch] = useReducer(
    formReducer<LoginForm>(),
    undefined,
    () => {
      // read once and removed (19.71: they stayed for the next person)
      const prefill = {
        username: sessionStorage.getItem("username") || "",
        password: "",
      };
      sessionStorage.removeItem("username");
      sessionStorage.removeItem("password");
      return prefill;
    },
  );
  const [ticket, setTicket] = useState<string | null>(null);
  const [code, setCode] = useState("");

  const onSubmit = async () => {
    if (
      !isTextInRange(form.username, 1, 255) ||
      !isByteLengthInRange(form.password, 6, 36)
    )
      return;

    try {
      const resp = await doLogin(form);
      if (resp.need_2fa && resp.ticket) {
        // two-step verification: ask for the code (19.61)
        setTicket(resp.ticket);
        setCode("");
        return;
      }
      if (!resp.status) {
        toast.warning(t("login-failed"), {
          description: t("login-failed-prompt", { reason: resp.error }),
        });
        return;
      }

      toast.success(t("login-success"), {
        description: t("login-success-prompt"),
      });

      if (
        form.username.trim() === "root" &&
        form.password.trim() === "coai123456"
      ) {
        toast.warning(t("admin.default-password"), {
          description: t("admin.default-password-prompt"),
          duration: 15000,
        });
      }

      validateToken(globalDispatch, resp.token);
      await router.navigate(back);
    } catch (err) {
      console.debug(err);
      toast.error(t("server-error"), {
        description: `${t("server-error-prompt")}\n${getErrorMessage(err)}`,
      });
    }
  };

  const submitCode = async () => {
    if (!ticket || code.trim().length < 6) return;
    const resp = await loginTwoFactor(ticket, code.trim());
    if (!resp.status || !resp.token) {
      toast.warning(t("login-failed"), {
        description: t("login-failed-prompt", { reason: resp.error }),
      });
      if (resp.error && resp.error.includes("重新输入")) setTicket(null);
      return;
    }
    toast.success(t("login-success"), {
      description: t("login-success-prompt"),
    });
    validateToken(globalDispatch, resp.token);
    await router.navigate(back);
  };

  // Enter submits the current step (the latest handlers, not the first ones)
  const enterRef = useRef<() => Promise<void>>(onSubmit);
  enterRef.current = ticket ? submitCode : onSubmit;
  useEffect(() => {
    const listener = async (e: KeyboardEvent) => {
      if (isEnter(e)) await enterRef.current();
    };

    document.addEventListener("keydown", listener);
    return () => document.removeEventListener("keydown", listener);
  }, []);

  return (
    <ScrollArea className={`w-full h-full grid place-items-center`}>
      <div className={`auth-container`}>
        <img className={`logo`} src={appLogo} alt="" />
        <div className={`title`}>
          {t("login")} {appName}
        </div>
        {from && (
          <div
            className={`auth-card mb-3 flex flex-col gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-sm text-amber-800 dark:text-amber-200`}
          >
            <p>{t("auth.login-required")}</p>
            <Button
              size={`sm`}
              className={`w-full gap-2`}
              onClick={() => router.navigate("/register", { state: { from } })}
            >
              <UserPlus className={`h-4 w-4`} />
              {t("auth.register-free-short")}
            </Button>
          </div>
        )}
        {ticket ? (
          <Card className={`auth-card`}>
            <CardContent className={`pb-0`}>
              <div className={`auth-wrapper`}>
                <Label>{t("twofa.login-title")}</Label>
                <p className={`text-xs text-muted-foreground`}>
                  {t("twofa.login-desc")}
                </p>
                <Input
                  autoFocus
                  value={code}
                  placeholder={`123456`}
                  className={`font-mono`}
                  onChange={(e) => setCode(e.target.value)}
                />
                <Button
                  tapScale={0.975}
                  classNameWrapper={`mt-2`}
                  onClick={submitCode}
                  className={`w-full`}
                  loading={true}
                  disabled={code.trim().length < 6}
                >
                  {t("twofa.login-submit")}
                </Button>
                <button
                  className={`mt-2 text-xs text-muted-foreground underline underline-offset-4`}
                  onClick={() => setTicket(null)}
                >
                  {t("twofa.login-back")}
                </button>
              </div>
            </CardContent>
          </Card>
        ) : (
          <Card className={`auth-card`}>
            <CardContent className={`pb-0`}>
              <div className={`auth-wrapper`}>
                <Label>
                  <Require />
                  {t("auth.username-or-email")}
                  <LengthRangeRequired
                    content={form.username}
                    min={1}
                    max={255}
                    hideOnEmpty={true}
                  />
                </Label>
                <Input
                  placeholder={t("auth.username-or-email-placeholder")}
                  value={form.username}
                  onChange={(e) =>
                    dispatch({
                      type: "update:username",
                      payload: e.target.value,
                    })
                  }
                />

                <Label>
                  <Require />
                  {t("auth.password")}
                  <LengthRangeRequired
                    content={form.password}
                    min={6}
                    max={36}
                    hideOnEmpty={true}
                  />
                </Label>
                <Input
                  placeholder={t("auth.password-placeholder")}
                  value={form.password}
                  type={"password"}
                  onChange={(e) =>
                    dispatch({
                      type: "update:password",
                      payload: e.target.value,
                    })
                  }
                />

                <Button
                  tapScale={0.975}
                  classNameWrapper={`mt-2`}
                  onClick={onSubmit}
                  className={`w-full`}
                  loading={true}
                >
                  {t("login")}
                </Button>
              </div>
            </CardContent>
          </Card>
        )}
        <div className={`auth-card mt-3`}>
          <Button
            variant={`outline`}
            className={`w-full gap-2`}
            onClick={() => router.navigate("/register", { state: { from } })}
          >
            <UserPlus className={`h-4 w-4`} />
            {gift > 0
              ? t("auth.register-free-gift", { quota: gift })
              : t("auth.register-free")}
          </Button>
        </div>
        <div className={`auth-card addition-wrapper`}>
          <div className={`row`}>
            {t("auth.forgot-password")}
            <a className={`link`} onClick={() => router.navigate("/forgot")}>
              {t("auth.reset-password")}
            </a>
          </div>
        </div>
      </div>
    </ScrollArea>
  );
}

function Auth() {
  return useDeeptrain ? <DeepAuth /> : <Login />;
}

export default Auth;
