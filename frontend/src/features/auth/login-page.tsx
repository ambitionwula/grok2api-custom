import { zodResolver } from "@hookform/resolvers/zod";
import { useForm, type FieldErrors } from "react-hook-form";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useNavigate } from "react-router-dom";
import { toast } from "sonner";
import { z } from "zod";

import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useAuth } from "@/shared/auth/use-auth";
import { GitHubMark } from "@/shared/components/github-mark";
import { SiteFooter } from "@/shared/components/site-footer";

const rememberedCredentialsKey = "grok2api.rememberedCredentials.v1";

type RememberedCredentials = {
  username: string;
  password: string;
};

function readRememberedCredentials(): RememberedCredentials | null {
  try {
    const raw = window.localStorage.getItem(rememberedCredentialsKey);
    if (!raw) return null;
    const value: unknown = JSON.parse(raw);
    if (!value || typeof value !== "object") return null;
    const credentials = value as Partial<RememberedCredentials>;
    if (typeof credentials.username !== "string" || typeof credentials.password !== "string" || !credentials.username || !credentials.password) return null;
    return { username: credentials.username, password: credentials.password };
  } catch {
    return null;
  }
}

function saveRememberedCredentials(credentials: RememberedCredentials): void {
  try {
    window.localStorage.setItem(rememberedCredentialsKey, JSON.stringify(credentials));
  } catch {
    // Browsers may disable local storage; login should still continue normally.
  }
}

function clearRememberedCredentials(): void {
  try {
    window.localStorage.removeItem(rememberedCredentialsKey);
  } catch {
    // Browsers may disable local storage; login should still continue normally.
  }
}

export function LoginPage() {
  const { t } = useTranslation();
  const { login, register: registerAccount } = useAuth();
  const navigate = useNavigate();
  const [mode, setMode] = useState<"login" | "register">("login");
  const [initialCredentials] = useState(readRememberedCredentials);
  const [rememberCredentials, setRememberCredentials] = useState(initialCredentials !== null);
  const schema = z.object({
    username: mode === "register"
      ? z.string().min(10, t("auth.usernameRegistrationRule")).max(100, t("auth.usernameRegistrationRule")).regex(/^[A-Za-z0-9_]+$/, t("auth.usernameRegistrationRule"))
      : z.string().min(1, t("auth.usernameRequired")),
    password: mode === "register"
      ? z.string().min(8, t("auth.registrationPasswordRule")).max(128, t("auth.registrationPasswordRule"))
      : z.string().min(1, t("auth.passwordRequired")),
    confirmPassword: z.string(),
  }).superRefine((values, context) => {
    if (mode === "register" && !values.confirmPassword) {
      context.addIssue({ code: "custom", path: ["confirmPassword"], message: t("auth.confirmPasswordRequired") });
    } else if (mode === "register" && values.password !== values.confirmPassword) {
      context.addIssue({ code: "custom", path: ["confirmPassword"], message: t("auth.passwordMismatch") });
    }
  });
  type LoginForm = z.infer<typeof schema>;
  const form = useForm<LoginForm>({
    resolver: zodResolver(schema),
    defaultValues: { username: initialCredentials?.username ?? "", password: initialCredentials?.password ?? "", confirmPassword: "" },
  });

  async function submit(values: LoginForm): Promise<void> {
    try {
      if (mode === "register") {
        await registerAccount(values.username, values.password);
      } else {
        await login(values.username, values.password);
        if (rememberCredentials) saveRememberedCredentials({ username: values.username, password: values.password });
        else clearRememberedCredentials();
      }
      navigate("/dashboard", { replace: true });
    } catch (error) {
      toast.error(error instanceof Error ? error.message : t("errors.generic"));
      form.setFocus("password");
    }
  }

  function invalid(errors: FieldErrors<LoginForm>): void {
    if (errors.username) {
      toast.error(errors.username.message);
      form.setFocus("username");
      return;
    }
    if (errors.password) {
      toast.error(errors.password.message);
      form.setFocus("password");
      return;
    }
    if (errors.confirmPassword) {
      toast.error(errors.confirmPassword.message);
      form.setFocus("confirmPassword");
    }
  }

  function switchMode(nextMode: "login" | "register"): void {
    setMode(nextMode);
    if (nextMode === "login") {
      const remembered = readRememberedCredentials();
      setRememberCredentials(remembered !== null);
      form.reset({ username: remembered?.username ?? "", password: remembered?.password ?? "", confirmPassword: "" });
      return;
    }
    form.reset({ username: "", password: "", confirmPassword: "" });
  }

  return (
    <div className="flex min-h-screen flex-col bg-background">
      <header className="mx-auto flex h-16 w-full max-w-[960px] items-center justify-between px-5 sm:px-8 lg:px-0">
        <span className="text-sm font-semibold text-foreground">{t("appName")}</span>
        <Button variant="ghost" size="icon" className="size-8 text-muted-foreground hover:text-foreground" asChild>
          <a href="https://github.com/ambitionwula/grok2api-custom" target="_blank" rel="noreferrer" aria-label="GitHub">
            <GitHubMark />
          </a>
        </Button>
      </header>

      <main className="mx-auto flex w-full max-w-[960px] flex-1 items-center justify-center px-5 py-12 sm:px-8 lg:px-0">
        <div className="grid w-full max-w-[840px] -translate-y-6 items-center lg:-translate-y-10 lg:grid-cols-[minmax(0,1fr)_1px_336px] lg:gap-14">
          <section className="hidden min-h-72 flex-col justify-center lg:flex">
            <p className="text-xs font-medium text-muted-foreground">{t("appName")}</p>
            <h2 className="mt-3 max-w-sm text-3xl font-medium leading-tight">{t("auth.productTitle")}</h2>
            <p className="mt-4 max-w-xs text-xs leading-6 text-muted-foreground">{t("auth.subtitle")}</p>
          </section>

          <div className="hidden h-64 bg-border lg:block" aria-hidden="true" />

          <section className="w-full max-w-[336px] justify-self-center lg:justify-self-auto">
          <div className="mb-6">
            <h1 className="text-xl font-medium">{mode === "register" ? t("auth.registerTitle") : t("auth.signIn")}</h1>
            <p className="mt-2 text-xs leading-5 text-muted-foreground lg:hidden">{t("auth.subtitle")}</p>
          </div>
          <form className="space-y-4" autoComplete={mode === "login" ? "on" : "off"} onSubmit={form.handleSubmit(submit, invalid)}>
            <div className="space-y-2">
              <Label htmlFor="username">{t("auth.username")}</Label>
              <Input id="username" className="h-9 bg-card" autoComplete={mode === "login" ? "username" : "off"} autoFocus aria-invalid={Boolean(form.formState.errors.username)} {...form.register("username")} />
              {mode === "register" ? <p className="text-xs leading-5 text-muted-foreground">{t("auth.usernameRegistrationRule")}</p> : null}
            </div>
            <div className="space-y-2">
              <Label htmlFor="password">{t("auth.password")}</Label>
              <Input id="password" className="h-9 bg-card" type="password" autoComplete={mode === "login" ? "current-password" : "new-password"} aria-invalid={Boolean(form.formState.errors.password)} {...form.register("password")} />
              {mode === "register" ? <p className="text-xs leading-5 text-muted-foreground">{t("auth.registrationPasswordRule")}</p> : null}
            </div>
            {mode === "register" ? <div className="space-y-2">
              <Label htmlFor="confirm-password">{t("auth.confirmPassword")}</Label>
              <Input id="confirm-password" className="h-9 bg-card" type="password" autoComplete="new-password" aria-invalid={Boolean(form.formState.errors.confirmPassword)} {...form.register("confirmPassword")} />
            </div> : null}
            {mode === "login" ? <div className="flex items-center gap-2">
              <Checkbox id="remember-credentials" checked={rememberCredentials} onCheckedChange={(checked) => setRememberCredentials(checked === true)} />
              <Label htmlFor="remember-credentials" className="cursor-pointer text-xs font-normal text-muted-foreground">{t("auth.rememberCredentials")}</Label>
            </div> : null}
            <Button type="submit" size="sm" className="w-full" disabled={form.formState.isSubmitting}>
              {form.formState.isSubmitting
                ? mode === "register" ? t("auth.registering") : t("auth.signingIn")
                : mode === "register" ? t("auth.register") : t("auth.signIn")}
            </Button>
          </form>
          <p className="mt-5 text-center text-xs text-muted-foreground">
            {mode === "register" ? t("auth.alreadyHaveAccount") : t("auth.noAccount")}{" "}
            <button type="button" className="font-medium text-foreground underline-offset-4 hover:underline" onClick={() => switchMode(mode === "register" ? "login" : "register")}>
              {mode === "register" ? t("auth.backToLogin") : t("auth.createAccount")}
            </button>
          </p>
          </section>
        </div>
      </main>
      <SiteFooter />
    </div>
  );
}
