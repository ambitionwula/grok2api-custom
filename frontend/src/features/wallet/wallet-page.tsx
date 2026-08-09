import { zodResolver } from "@hookform/resolvers/zod";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { CircleDollarSign, Clock3, CreditCard, ExternalLink, WalletCards } from "lucide-react";
import { useState } from "react";
import { useForm, useWatch } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { z } from "zod";

import { AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle } from "@/components/ui/alert-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { createPayment, getWallet, type PaymentSubmissionDTO, type RechargeStatus } from "@/features/wallet/wallet-api";
import { ErrorState, LoadingState } from "@/shared/components/data-state";
import { PageHeader } from "@/shared/components/page-header";
import { formatDateTime } from "@/shared/lib/format";

const USD_TICKS = 10_000_000_000;

export function WalletPage() {
  const { t, i18n } = useTranslation();
  const queryClient = useQueryClient();
  const walletQuery = useQuery({ queryKey: ["wallet"], queryFn: getWallet });
  const minimumUsd = (walletQuery.data?.payment.minTopUpUsdTicks ?? USD_TICKS) / USD_TICKS;
  const schema = z.object({
    amountUsd: z.number({ error: t("wallet.amountRequired") }).min(minimumUsd, t("wallet.amountRange", { minimum: minimumUsd })).max(100_000, t("wallet.amountRange", { minimum: minimumUsd })),
  });
  type RechargeForm = z.infer<typeof schema>;
  const form = useForm<RechargeForm>({ resolver: zodResolver(schema), defaultValues: {} });
  const watchedAmountUsd = useWatch({ control: form.control, name: "amountUsd" });
  const [selectedMethod, setSelectedMethod] = useState("");
  const [confirming, setConfirming] = useState<RechargeForm | null>(null);
  const mutation = useMutation({
    mutationFn: (values: RechargeForm) => {
      const method = selectedMethod || walletQuery.data?.payment.methods[0]?.type || "";
      return createPayment(Math.round(values.amountUsd * USD_TICKS), method);
    },
    onSuccess: (submission) => {
      void queryClient.invalidateQueries({ queryKey: ["wallet"] });
      toast.success(t("wallet.redirecting"));
      submitGatewayForm(submission);
    },
    onError: (error) => toast.error(error instanceof Error ? error.message : t("errors.generic")),
  });

  if (walletQuery.isPending) return <LoadingState />;
  if (walletQuery.isError) return <ErrorState message={walletQuery.error.message} onRetry={() => void walletQuery.refetch()} />;

  const wallet = walletQuery.data;
  const activeMethod = selectedMethod || wallet.payment.methods[0]?.type || "";
  const amountUsd = Number.isFinite(watchedAmountUsd) ? watchedAmountUsd : 0;
  const paymentAmountMinor = Math.max(0, Math.round(amountUsd * wallet.payment.unitPriceMinor));
  const methodNames = new Map(wallet.payment.methods.map((method) => [method.type, method.name]));

  return (
    <div className="space-y-8">
      <PageHeader title={t("wallet.title")} description={t("wallet.description")} />

      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <WalletMetric icon={WalletCards} label={t("wallet.availableBalance")} value={usd(wallet.remainingUsdTicks, i18n.language)} emphasis />
        <WalletMetric icon={CircleDollarSign} label={t("wallet.totalCredit")} value={usd(wallet.creditUsdTicks, i18n.language)} />
        <WalletMetric icon={CreditCard} label={t("wallet.usedBalance")} value={usd(wallet.billedUsageUsdTicks, i18n.language)} />
        <WalletMetric icon={Clock3} label={t("wallet.reservedBalance")} value={usd(wallet.reservedUsageUsdTicks, i18n.language)} />
      </div>

      <div className="grid gap-6 lg:grid-cols-[minmax(0,1.5fr)_minmax(320px,0.75fr)]">
        <section className="min-w-0 overflow-hidden rounded-xl border bg-card">
          <div className="border-b px-5 py-4">
            <h2 className="font-medium">{t("wallet.rechargeHistory")}</h2>
            <p className="mt-1 text-xs text-muted-foreground">{t("wallet.rechargeHistoryHelp")}</p>
          </div>
          {wallet.recharges.length === 0 ? (
            <div className="flex min-h-48 items-center justify-center text-sm text-muted-foreground">{t("wallet.noRecharges")}</div>
          ) : (
            <div className="overflow-x-auto">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t("wallet.creditAmount")}</TableHead>
                    <TableHead>{t("wallet.paymentAmount")}</TableHead>
                    <TableHead>{t("wallet.paymentMethod")}</TableHead>
                    <TableHead>{t("wallet.status")}</TableHead>
                    <TableHead>{t("wallet.tradeNo")}</TableHead>
                    <TableHead>{t("wallet.createdAt")}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>{wallet.recharges.map((order) => (
                  <TableRow key={order.id}>
                    <TableCell className="font-medium">{usd(order.creditUsdTicks, i18n.language)}</TableCell>
                    <TableCell>{currencyMinor(order.paymentAmountMinor, order.currency, i18n.language)}</TableCell>
                    <TableCell>{methodNames.get(order.paymentMethod) || order.paymentMethod}</TableCell>
                    <TableCell><RechargeBadge status={order.status} /></TableCell>
                    <TableCell className="max-w-48 truncate font-mono text-xs text-muted-foreground" title={order.tradeNo}>{order.tradeNo}</TableCell>
                    <TableCell className="whitespace-nowrap text-muted-foreground">{formatDateTime(order.createdAt, i18n.language)}</TableCell>
                  </TableRow>
                ))}</TableBody>
              </Table>
            </div>
          )}
        </section>

        <section className="h-fit rounded-xl border bg-card p-5">
          <h2 className="font-medium">{t("wallet.recharge")}</h2>
          <p className="mt-1 text-xs leading-5 text-muted-foreground">{t(wallet.payment.enabled ? "wallet.rechargeHelp" : "wallet.paymentUnavailable")}</p>
          <form className="mt-5 space-y-5" onSubmit={form.handleSubmit(setConfirming)}>
            <div className="space-y-2">
              <Label htmlFor="wallet-recharge-amount">{t("wallet.amountUsd")}</Label>
              <Input id="wallet-recharge-amount" type="number" min={minimumUsd} max={100_000} step={0.01} placeholder={t("wallet.amountPlaceholder")} disabled={!wallet.payment.enabled} {...form.register("amountUsd", { valueAsNumber: true })} />
              {form.formState.errors.amountUsd ? <p className="text-xs text-destructive">{form.formState.errors.amountUsd.message}</p> : null}
            </div>
            <div className="space-y-2">
              <Label>{t("wallet.paymentMethod")}</Label>
              <div className="grid grid-cols-2 gap-2">
                {wallet.payment.methods.map((method) => (
                  <Button key={method.type} type="button" variant={activeMethod === method.type ? "default" : "outline"} disabled={!wallet.payment.enabled} onClick={() => {
                    if (method.type === "wxpay") {
                      toast.info(t("wallet.wechatComingSoon"));
                      return;
                    }
                    setSelectedMethod(method.type);
                  }}>
                    {method.name}
                  </Button>
                ))}
              </div>
            </div>
            <div className="rounded-lg bg-muted/50 p-4">
              <div className="flex items-center justify-between gap-4 text-sm">
                <span className="text-muted-foreground">{t("wallet.estimatedPayment")}</span>
                <span className="font-semibold">{amountUsd > 0 ? currencyMinor(paymentAmountMinor, wallet.payment.currency, i18n.language) : "—"}</span>
              </div>
              <p className="mt-2 text-xs text-muted-foreground">{t("wallet.exchangeRate", { price: currencyMinor(wallet.payment.unitPriceMinor, wallet.payment.currency, i18n.language) })}</p>
            </div>
            <Button type="submit" className="w-full gap-2" disabled={!wallet.payment.enabled || !activeMethod || amountUsd <= 0 || mutation.isPending}>
              {t("wallet.payNow")}<ExternalLink className="size-4" />
            </Button>
          </form>
        </section>
      </div>

      <AlertDialog open={confirming !== null} onOpenChange={(open) => { if (!open) setConfirming(null); }}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("wallet.confirmTitle")}</AlertDialogTitle>
            <AlertDialogDescription>
              {confirming ? t("wallet.confirmDescription", {
                credit: usd(Math.round(confirming.amountUsd * USD_TICKS), i18n.language),
                payment: currencyMinor(Math.round(confirming.amountUsd * wallet.payment.unitPriceMinor), wallet.payment.currency, i18n.language),
                method: methodNames.get(activeMethod) || activeMethod,
              }) : ""}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("common.cancel")}</AlertDialogCancel>
            <AlertDialogAction disabled={mutation.isPending} onClick={() => { if (confirming) mutation.mutate(confirming); }}>{t("wallet.continuePayment")}</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}

function submitGatewayForm(submission: PaymentSubmissionDTO): void {
  const form = document.createElement("form");
  form.method = "POST";
  form.action = submission.gatewayUrl;
  form.style.display = "none";
  for (const [name, value] of Object.entries(submission.form)) {
    const input = document.createElement("input");
    input.type = "hidden";
    input.name = name;
    input.value = value;
    form.appendChild(input);
  }
  document.body.appendChild(form);
  form.submit();
}

function WalletMetric({ icon: Icon, label, value, emphasis = false }: { icon: typeof WalletCards; label: string; value: string; emphasis?: boolean }) {
  return (
    <div className="rounded-xl border bg-card p-5">
      <div className="flex items-center justify-between text-muted-foreground"><span className="text-xs">{label}</span><Icon className="size-4" /></div>
      <div className={emphasis ? "mt-3 text-2xl font-semibold" : "mt-3 text-xl font-medium"}>{value}</div>
    </div>
  );
}

function RechargeBadge({ status }: { status: RechargeStatus }) {
  const { t } = useTranslation();
  return <Badge variant={status === "success" ? "default" : "secondary"} className={status === "failed" ? "text-destructive" : undefined}>{t("wallet.statuses." + status)}</Badge>;
}

function usd(ticks: number, locale: string): string {
  return new Intl.NumberFormat(locale, { style: "currency", currency: "USD", minimumFractionDigits: 2, maximumFractionDigits: 4 }).format(ticks / USD_TICKS);
}

function currencyMinor(value: number, currency: string, locale: string): string {
  return new Intl.NumberFormat(locale, { style: "currency", currency, minimumFractionDigits: 2, maximumFractionDigits: 2 }).format(value / 100);
}
