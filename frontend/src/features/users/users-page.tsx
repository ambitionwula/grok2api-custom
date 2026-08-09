import { zodResolver } from "@hookform/resolvers/zod";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Copy, CreditCard, MoreHorizontal, Pencil, Plus, Search, Trash2 } from "lucide-react";
import { useState } from "react";
import { useForm, useWatch } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { z } from "zod";

import { AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle } from "@/components/ui/alert-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Textarea } from "@/components/ui/textarea";
import { adjustBillingUserBalance, createBillingUser, deleteBillingUser, getBillingUserSecret, listBillingUsers, updateBillingUser, type BillingUserDTO } from "@/features/users/users-api";
import { CopyButton } from "@/shared/components/copy-button";
import { EmptyState, ErrorState, LoadingState } from "@/shared/components/data-state";
import { PageHeader } from "@/shared/components/page-header";
import { Pagination } from "@/shared/components/pagination";
import { useDebouncedValue } from "@/shared/hooks/use-debounced-value";
import { formatDateTime } from "@/shared/lib/format";

const USD_TICKS = 10_000_000_000;

type Editor = BillingUserDTO | "new" | null;

export function UsersPage() {
  const { t, i18n } = useTranslation();
  const queryClient = useQueryClient();
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [search, setSearch] = useState("");
  const [status, setStatus] = useState("");
  const [editor, setEditor] = useState<Editor>(null);
  const [balanceUser, setBalanceUser] = useState<BillingUserDTO | null>(null);
  const [balanceDelta, setBalanceDelta] = useState(10);
  const [deleting, setDeleting] = useState<BillingUserDTO | null>(null);
  const [secret, setSecret] = useState<string | null>(null);
  const debouncedSearch = useDebouncedValue(search);

  const schema = z.object({
    username: z.string().min(1, t("errors.required")).max(100),
    displayName: z.string().max(160),
    remark: z.string().max(500, t("users.remarkTooLong")),
    password: z.string(),
    enabled: z.boolean(),
    initialBalanceUsd: z.number().min(0).max(900_000),
    rpmLimit: z.number().int().min(0).max(100_000),
    maxConcurrent: z.number().int().min(0).max(1_024),
  }).superRefine((value, context) => {
    if (editor === "new" && value.password.length < 8) {
      context.addIssue({ code: "custom", path: ["password"], message: t("errors.minPassword") });
    }
    if (editor !== "new" && value.password && value.password.length < 8) {
      context.addIssue({ code: "custom", path: ["password"], message: t("errors.minPassword") });
    }
  });
  type UserForm = z.infer<typeof schema>;
  const form = useForm<UserForm>({
    resolver: zodResolver(schema),
    defaultValues: { username: "", displayName: "", remark: "", password: "", enabled: true, initialBalanceUsd: 10, rpmLimit: 120, maxConcurrent: 8 },
  });
  const remark = useWatch({ control: form.control, name: "remark" });
  const userEnabled = useWatch({ control: form.control, name: "enabled" });

  const usersQuery = useQuery({
    queryKey: ["billing-users", page, pageSize, debouncedSearch, status],
    queryFn: () => listBillingUsers({ page, pageSize, search: debouncedSearch, status }),
  });

  const saveMutation = useMutation<{ user: BillingUserDTO; secret: string } | BillingUserDTO, Error, UserForm>({
    mutationFn: (values: UserForm) => {
      if (editor === "new") {
        return createBillingUser({
          username: values.username,
          displayName: values.displayName,
          remark: values.remark,
          password: values.password,
          enabled: values.enabled,
          initialBalanceUsdTicks: Math.round(values.initialBalanceUsd * USD_TICKS),
          rpmLimit: values.rpmLimit,
          maxConcurrent: values.maxConcurrent,
        });
      }
      if (!editor) throw new Error(t("errors.generic"));
      return updateBillingUser(editor.id, { displayName: values.displayName, remark: values.remark, password: values.password || undefined, enabled: values.enabled });
    },
    onSuccess: (result) => {
      void queryClient.invalidateQueries({ queryKey: ["billing-users"] });
      if ("secret" in result) setSecret(result.secret);
      setEditor(null);
      toast.success(t("users.saved"));
    },
    onError: showError,
  });

  const balanceMutation = useMutation({
    mutationFn: () => {
      if (!balanceUser) throw new Error(t("errors.generic"));
      return adjustBillingUserBalance(balanceUser.id, Math.round(balanceDelta * USD_TICKS));
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["billing-users"] });
      setBalanceUser(null);
      toast.success(t("users.balanceUpdated"));
    },
    onError: showError,
  });

  const secretMutation = useMutation({
    mutationFn: getBillingUserSecret,
    onSuccess: (value) => setSecret(value.secret),
    onError: showError,
  });

  const deleteMutation = useMutation({
    mutationFn: deleteBillingUser,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["billing-users"] });
      setDeleting(null);
      toast.success(t("users.deleted"));
    },
    onError: showError,
  });

  function showError(error: unknown): void {
    toast.error(error instanceof Error ? error.message : t("errors.generic"));
  }

  function beginCreate(): void {
    setEditor("new");
    form.reset({ username: "", displayName: "", remark: "", password: "", enabled: true, initialBalanceUsd: 10, rpmLimit: 120, maxConcurrent: 8 });
  }

  function beginEdit(user: BillingUserDTO): void {
    setEditor(user);
    form.reset({ username: user.username, displayName: user.displayName, remark: user.remark, password: "", enabled: user.enabled, initialBalanceUsd: user.creditUsdTicks / USD_TICKS, rpmLimit: 120, maxConcurrent: 8 });
  }

  function openBalance(user: BillingUserDTO): void {
    setBalanceUser(user);
    setBalanceDelta(10);
  }

  function money(ticks: number): string {
    return new Intl.NumberFormat(i18n.language, { style: "currency", currency: "USD", minimumFractionDigits: 2, maximumFractionDigits: 4 }).format(ticks / USD_TICKS);
  }

  const result = usersQuery.data;
  return (
    <div className="space-y-5">
      <PageHeader title={t("users.title")} description={t("users.description")} actions={<Button size="sm" onClick={beginCreate}><Plus />{t("users.create")}</Button>} />

      <div className="flex flex-col gap-3 sm:flex-row sm:items-center">
        <div className="relative max-w-sm flex-1"><Search className="absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" /><Input value={search} onChange={(event) => { setSearch(event.target.value); setPage(1); }} placeholder={t("users.search")} className="pl-9" /></div>
        <Select value={status || "all"} onValueChange={(value) => { setStatus(value === "all" ? "" : value); setPage(1); }}><SelectTrigger className="w-full sm:w-36"><SelectValue /></SelectTrigger><SelectContent><SelectItem value="all">{t("common.all")}</SelectItem><SelectItem value="active">{t("common.enabled")}</SelectItem><SelectItem value="disabled">{t("common.disabled")}</SelectItem></SelectContent></Select>
      </div>

      {usersQuery.isLoading ? <LoadingState /> : usersQuery.isError ? <ErrorState message={t("errors.generic")} onRetry={() => void usersQuery.refetch()} /> : !result || result.items.length === 0 ? <EmptyState /> : (
        <div className="overflow-x-auto rounded-xl border bg-card">
          <Table className="min-w-[1080px]">
            <TableHeader><TableRow><TableHead>{t("users.user")}</TableHead><TableHead>{t("users.remark")}</TableHead><TableHead>{t("users.status")}</TableHead><TableHead>{t("users.balance")}</TableHead><TableHead>{t("users.used")}</TableHead><TableHead>{t("users.key")}</TableHead><TableHead>{t("users.lastUsed")}</TableHead><TableHead className="w-12" /></TableRow></TableHeader>
            <TableBody>{result.items.map((user) => (
              <TableRow key={user.id}>
                <TableCell><div className="font-medium">{user.displayName || user.username}</div><div className="text-xs text-muted-foreground">@{user.username}</div></TableCell>
                <TableCell className="max-w-56 truncate text-muted-foreground" title={user.remark || undefined}>{user.remark || "—"}</TableCell>
                <TableCell><Badge variant={user.enabled ? "default" : "secondary"}>{user.enabled ? t("common.enabled") : t("common.disabled")}</Badge></TableCell>
                <TableCell className="font-medium">{money(user.remainingUsdTicks)}</TableCell>
                <TableCell><div>{money(user.billedUsageUsdTicks)}</div>{user.reservedUsageUsdTicks > 0 ? <div className="text-xs text-muted-foreground">{t("users.reserved", { value: money(user.reservedUsageUsdTicks) })}</div> : null}</TableCell>
                <TableCell><code className="text-xs">gkp_{user.clientKeyPrefix}...</code></TableCell>
                <TableCell className="text-muted-foreground">{user.lastUsedAt ? formatDateTime(user.lastUsedAt, i18n.language) : "—"}</TableCell>
                <TableCell><DropdownMenu><DropdownMenuTrigger asChild><Button variant="ghost" size="icon" className="size-8"><MoreHorizontal /></Button></DropdownMenuTrigger><DropdownMenuContent align="end"><DropdownMenuItem onClick={() => beginEdit(user)}><Pencil />{t("common.edit")}</DropdownMenuItem><DropdownMenuItem onClick={() => openBalance(user)}><CreditCard />{t("users.adjustBalance")}</DropdownMenuItem><DropdownMenuItem onClick={() => secretMutation.mutate(user.id)}><Copy />{t("users.viewKey")}</DropdownMenuItem><DropdownMenuSeparator /><DropdownMenuItem className="text-destructive focus:text-destructive" onClick={() => setDeleting(user)}><Trash2 />{t("common.delete")}</DropdownMenuItem></DropdownMenuContent></DropdownMenu></TableCell>
              </TableRow>
            ))}</TableBody>
          </Table>
        </div>
      )}

      {result ? <Pagination page={page} pageSize={pageSize} total={result.total} onPageChange={setPage} onPageSizeChange={(value) => { setPageSize(value); setPage(1); }} /> : null}

      <Dialog open={editor !== null} onOpenChange={(open) => { if (!open) setEditor(null); }}><DialogContent><DialogHeader><DialogTitle>{editor === "new" ? t("users.create") : t("users.edit")}</DialogTitle><DialogDescription>{t("users.formDescription")}</DialogDescription></DialogHeader><form className="space-y-4" onSubmit={form.handleSubmit((values) => saveMutation.mutate(values))}>
        <div className="grid gap-4 sm:grid-cols-2"><div className="space-y-2"><Label htmlFor="user-username">{t("users.username")}</Label><Input id="user-username" disabled={editor !== "new"} {...form.register("username")} />{form.formState.errors.username ? <p className="text-xs text-destructive">{form.formState.errors.username.message}</p> : null}</div><div className="space-y-2"><Label htmlFor="user-display-name">{t("users.displayName")}</Label><Input id="user-display-name" {...form.register("displayName")} /></div></div>
        <div className="space-y-2"><Label htmlFor="user-remark">{t("users.remark")}</Label><Textarea id="user-remark" rows={3} maxLength={500} placeholder={t("users.remarkPlaceholder")} {...form.register("remark")} /><div className="flex items-start justify-between gap-3"><p className="text-xs text-muted-foreground">{t("users.remarkHelp")}</p><span className="shrink-0 text-[10px] text-muted-foreground">{remark.length}/500</span></div>{form.formState.errors.remark ? <p className="text-xs text-destructive">{form.formState.errors.remark.message}</p> : null}</div>
        <div className="space-y-2"><Label htmlFor="user-password">{editor === "new" ? t("users.password") : t("users.newPassword")}</Label><Input id="user-password" type="password" autoComplete="new-password" placeholder={editor === "new" ? "" : t("users.passwordUnchanged")} {...form.register("password")} />{form.formState.errors.password ? <p className="text-xs text-destructive">{form.formState.errors.password.message}</p> : null}</div>
        {editor === "new" ? <div className="grid gap-4 sm:grid-cols-3"><div className="space-y-2"><Label htmlFor="initial-balance">{t("users.initialBalance")}</Label><Input id="initial-balance" type="number" min="0" step="0.01" {...form.register("initialBalanceUsd", { valueAsNumber: true })} /></div><div className="space-y-2"><Label htmlFor="user-rpm">RPM</Label><Input id="user-rpm" type="number" min="0" {...form.register("rpmLimit", { valueAsNumber: true })} /></div><div className="space-y-2"><Label htmlFor="user-concurrency">{t("users.concurrency")}</Label><Input id="user-concurrency" type="number" min="0" {...form.register("maxConcurrent", { valueAsNumber: true })} /></div></div> : null}
        <div className="flex items-center justify-between rounded-lg border p-3"><div><Label htmlFor="user-enabled">{t("users.enabled")}</Label><p className="text-xs text-muted-foreground">{t("users.enabledHelp")}</p></div><Switch id="user-enabled" checked={userEnabled} onCheckedChange={(value) => form.setValue("enabled", value)} /></div>
        <DialogFooter><Button type="button" variant="secondary" onClick={() => setEditor(null)}>{t("common.cancel")}</Button><Button type="submit" disabled={saveMutation.isPending}>{t("common.save")}</Button></DialogFooter>
      </form></DialogContent></Dialog>

      <Dialog open={balanceUser !== null} onOpenChange={(open) => { if (!open) setBalanceUser(null); }}><DialogContent><DialogHeader><DialogTitle>{t("users.adjustBalance")}</DialogTitle><DialogDescription>{balanceUser ? t("users.balanceDescription", { user: balanceUser.username, balance: money(balanceUser.remainingUsdTicks) }) : ""}</DialogDescription></DialogHeader><div className="space-y-2"><Label htmlFor="balance-delta">{t("users.balanceDelta")}</Label><Input id="balance-delta" type="number" step="0.01" value={balanceDelta} onChange={(event) => setBalanceDelta(Number(event.target.value))} /><p className="text-xs text-muted-foreground">{t("users.balanceDeltaHelp")}</p></div><DialogFooter><Button variant="secondary" onClick={() => setBalanceUser(null)}>{t("common.cancel")}</Button><Button disabled={!balanceDelta || balanceMutation.isPending} onClick={() => balanceMutation.mutate()}>{t("common.save")}</Button></DialogFooter></DialogContent></Dialog>

      <Dialog open={secret !== null} onOpenChange={(open) => { if (!open) setSecret(null); }}><DialogContent><DialogHeader><DialogTitle>{t("users.apiKey")}</DialogTitle><DialogDescription>{t("users.apiKeyDescription")}</DialogDescription></DialogHeader><div className="flex items-center gap-2 rounded-lg border bg-muted/30 p-3"><code className="min-w-0 flex-1 break-all text-xs">{secret}</code>{secret ? <CopyButton value={secret} /> : null}</div><DialogFooter><Button onClick={() => setSecret(null)}>{t("common.close")}</Button></DialogFooter></DialogContent></Dialog>

      <AlertDialog open={deleting !== null} onOpenChange={(open) => { if (!open) setDeleting(null); }}><AlertDialogContent><AlertDialogHeader><AlertDialogTitle>{t("users.deleteTitle")}</AlertDialogTitle><AlertDialogDescription>{deleting ? t("users.deleteDescription", { user: deleting.username }) : ""}</AlertDialogDescription></AlertDialogHeader><AlertDialogFooter><AlertDialogCancel>{t("common.cancel")}</AlertDialogCancel><AlertDialogAction onClick={() => { if (deleting) deleteMutation.mutate(deleting.id); }}>{t("common.delete")}</AlertDialogAction></AlertDialogFooter></AlertDialogContent></AlertDialog>
    </div>
  );
}
