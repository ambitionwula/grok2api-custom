import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { CircleCheckBig, Search } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";

import { AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle } from "@/components/ui/alert-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { completeRechargeOrder, listRechargeOrders, type RechargeOrderDTO, type RechargeStatus } from "@/features/wallet/wallet-api";
import { EmptyState, ErrorState, LoadingState } from "@/shared/components/data-state";
import { PageHeader } from "@/shared/components/page-header";
import { Pagination } from "@/shared/components/pagination";
import { useDebouncedValue } from "@/shared/hooks/use-debounced-value";
import { formatDateTime } from "@/shared/lib/format";

const USD_TICKS = 10_000_000_000;

export function RechargeRequestsPage() {
  const { t, i18n } = useTranslation();
  const queryClient = useQueryClient();
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [search, setSearch] = useState("");
  const [status, setStatus] = useState("");
  const [completing, setCompleting] = useState<RechargeOrderDTO | null>(null);
  const debouncedSearch = useDebouncedValue(search);
  const ordersQuery = useQuery({
    queryKey: ["recharge-orders", page, pageSize, debouncedSearch, status],
    queryFn: () => listRechargeOrders({ page, pageSize, search: debouncedSearch, status, sortBy: "createdAt", sortOrder: "desc" }),
  });
  const completeMutation = useMutation({
    mutationFn: () => {
      if (!completing) throw new Error("missing recharge order");
      return completeRechargeOrder(completing.id);
    },
    onSuccess: () => {
      toast.success(t("rechargeAdmin.completed"));
      setCompleting(null);
      void queryClient.invalidateQueries({ queryKey: ["recharge-orders"] });
      void queryClient.invalidateQueries({ queryKey: ["billing-users"] });
    },
    onError: (error) => toast.error(error instanceof Error ? error.message : t("errors.generic")),
  });

  const result = ordersQuery.data;
  return (
    <div className="space-y-6">
      <PageHeader title={t("rechargeAdmin.title")} description={t("rechargeAdmin.description")} />
      <div className="flex flex-col gap-3 sm:flex-row">
        <div className="relative min-w-0 flex-1">
          <Search className="pointer-events-none absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
          <Input className="pl-9" value={search} onChange={(event) => { setSearch(event.target.value); setPage(1); }} placeholder={t("rechargeAdmin.search")} />
        </div>
        <Select value={status || "all"} onValueChange={(value) => { setStatus(value === "all" ? "" : value); setPage(1); }}>
          <SelectTrigger className="w-full sm:w-40"><SelectValue /></SelectTrigger>
          <SelectContent>
            <SelectItem value="pending">{t("wallet.statuses.pending")}</SelectItem>
            <SelectItem value="success">{t("wallet.statuses.success")}</SelectItem>
            <SelectItem value="failed">{t("wallet.statuses.failed")}</SelectItem>
            <SelectItem value="all">{t("common.all")}</SelectItem>
          </SelectContent>
        </Select>
      </div>

      {ordersQuery.isPending ? <LoadingState /> : ordersQuery.isError ? <ErrorState message={ordersQuery.error.message} onRetry={() => void ordersQuery.refetch()} /> : !result || result.items.length === 0 ? <EmptyState /> : (
        <div className="overflow-x-auto rounded-xl border bg-card">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t("rechargeAdmin.user")}</TableHead>
                <TableHead>{t("wallet.creditAmount")}</TableHead>
                <TableHead>{t("wallet.paymentAmount")}</TableHead>
                <TableHead>{t("wallet.paymentMethod")}</TableHead>
                <TableHead>{t("wallet.status")}</TableHead>
                <TableHead>{t("wallet.tradeNo")}</TableHead>
                <TableHead>{t("wallet.createdAt")}</TableHead>
                <TableHead className="w-24" />
              </TableRow>
            </TableHeader>
            <TableBody>{result.items.map((order) => (
              <TableRow key={order.id}>
                <TableCell><div className="font-medium">{order.userDisplayName || order.username}</div><div className="text-xs text-muted-foreground">@{order.username}</div></TableCell>
                <TableCell className="font-medium">{usd(order.creditUsdTicks, i18n.language)}</TableCell>
                <TableCell>{currencyMinor(order.paymentAmountMinor, order.currency, i18n.language)}</TableCell>
                <TableCell>{order.paymentMethod}</TableCell>
                <TableCell><RechargeBadge status={order.status} /></TableCell>
                <TableCell className="max-w-48 truncate font-mono text-xs text-muted-foreground" title={order.tradeNo}>{order.tradeNo}</TableCell>
                <TableCell className="whitespace-nowrap text-muted-foreground">{formatDateTime(order.createdAt, i18n.language)}</TableCell>
                <TableCell>{order.status === "pending" ? (
                  <Button variant="ghost" size="sm" className="gap-1 text-emerald-600" onClick={() => setCompleting(order)}>
                    <CircleCheckBig className="size-4" />{t("rechargeAdmin.manualComplete")}
                  </Button>
                ) : null}</TableCell>
              </TableRow>
            ))}</TableBody>
          </Table>
        </div>
      )}
      {result ? <Pagination page={page} pageSize={pageSize} total={result.total} onPageChange={setPage} onPageSizeChange={(value) => { setPageSize(value); setPage(1); }} /> : null}

      <AlertDialog open={completing !== null} onOpenChange={(open) => { if (!open) setCompleting(null); }}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("rechargeAdmin.completeTitle")}</AlertDialogTitle>
            <AlertDialogDescription>{completing ? t("rechargeAdmin.completeDescription", {
              user: completing.username,
              amount: usd(completing.creditUsdTicks, i18n.language),
              tradeNo: completing.tradeNo,
            }) : ""}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("common.cancel")}</AlertDialogCancel>
            <AlertDialogAction disabled={completeMutation.isPending} onClick={() => completeMutation.mutate()}>{t("rechargeAdmin.manualComplete")}</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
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
