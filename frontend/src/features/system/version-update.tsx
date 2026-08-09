import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowUpRight, Download, Info, RefreshCw } from "lucide-react";
import { type ReactNode, useState } from "react";
import { useTranslation } from "react-i18next";

import { AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle } from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { applyManagedUpdate, checkForUpdates, getManagedUpdateStatus, getVersionInfo } from "@/entities/system/system-api";
import { cn } from "@/shared/lib/cn";
import { formatDateTime } from "@/shared/lib/format";

const versionQueryKey = ["system-version"] as const;
const managedUpdateQueryKey = ["managed-update-status"] as const;

function useVersionInfo() {
  return useQuery({
    queryKey: versionQueryKey,
    queryFn: getVersionInfo,
    staleTime: 60_000,
    retry: 1,
  });
}

function useCheckForUpdates() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: checkForUpdates,
    onSuccess: (value) => queryClient.setQueryData(versionQueryKey, value),
  });
}

export function CurrentVersionLabel() {
  const versionQuery = useVersionInfo();
  const version = versionQuery.data?.currentVersion;
  if (!version) return null;
  return <span className="font-mono text-[10px] font-normal text-muted-foreground">{version}</span>;
}

export function VersionUpdateBanner() {
  const { t } = useTranslation();
  const versionQuery = useVersionInfo();
  const checkMutation = useCheckForUpdates();
  const version = versionQuery.data;
  if (!version?.updateAvailable) return null;

  return (
    <section className="flex flex-col gap-3 rounded-lg bg-amber-500/10 px-4 py-3 sm:flex-row sm:items-center sm:justify-between">
      <div className="min-w-0">
        <p className="text-sm font-medium">{t("updates.available", { version: version.latestVersion })}</p>
        <p className="mt-0.5 text-xs text-muted-foreground">{t("updates.currentSummary", { version: version.currentVersion })}</p>
      </div>
      <div className="flex shrink-0 items-center gap-0.5">
        {version.releaseUrl ? (
          <Button variant="ghost" size="sm" className="h-7 px-2.5 text-xs font-normal text-muted-foreground hover:text-foreground" asChild>
            <a href={version.releaseUrl} target="_blank" rel="noreferrer">{t("updates.viewRelease")}<ArrowUpRight className="size-3.5" /></a>
          </Button>
        ) : null}
        {version.releaseUrl ? <span className="mx-1 h-3 w-px bg-border/70" /> : null}
        <Button variant="ghost" size="sm" className="h-7 px-2.5 text-xs font-normal text-muted-foreground hover:text-foreground" disabled={checkMutation.isPending} onClick={() => checkMutation.mutate()}>
          {checkMutation.isPending ? <Spinner /> : <RefreshCw className="size-3.5" />}{t("updates.checkNow")}
        </Button>
      </div>
    </section>
  );
}

export function VersionUpdateSection() {
  const { t, i18n } = useTranslation();
  const versionQuery = useVersionInfo();
  const checkMutation = useCheckForUpdates();
  const version = versionQuery.data;
  const localProject = version?.mode === "local";
  const requestError = versionQuery.error instanceof Error ? versionQuery.error.message : "";
  const checkError = checkMutation.error instanceof Error ? checkMutation.error.message : "";
  const error = version?.error || checkError || requestError;

  return (
    <div className="w-full space-y-8">
      <section className="space-y-3">
        <div className="flex min-h-8 items-center px-1">
          <h2 className="text-sm font-medium tracking-tight">{t("updates.title")}</h2>
        </div>
        <div className="flex items-start gap-3 rounded-md bg-amber-500/10 px-4 py-3">
          <Info className="mt-0.5 size-4 shrink-0 text-amber-700 dark:text-amber-300" />
          <div className="min-w-0">
            <p className="text-xs font-medium">{t(localProject ? "updates.localNoteTitle" : "updates.noteTitle")}</p>
            <p className="mt-1 text-xs leading-5 text-muted-foreground">{t(localProject ? "updates.localNoteDescription" : "updates.noteDescription")}</p>
          </div>
        </div>
        <div className="space-y-0">
          {localProject ? (
            <VersionField label={t("updates.projectName")} description={t("updates.projectNameHelp")}>
              <VersionValue>{version?.projectName || "-"}</VersionValue>
            </VersionField>
          ) : null}
          <VersionField label={t("updates.currentVersion")} description={t("updates.currentVersionHelp")}>
            <div className="flex min-w-0 items-center gap-2">
              <div className="min-w-0 flex-1"><VersionValue>{version?.currentVersion || "-"}</VersionValue></div>
              <Button type="button" variant="secondary" size="sm" className="shrink-0" disabled={versionQuery.isPending || checkMutation.isPending} onClick={() => checkMutation.mutate()}>
                {versionQuery.isPending || checkMutation.isPending ? <Spinner /> : <RefreshCw />}{t(localProject ? "updates.refreshInfo" : "updates.checkNow")}
              </Button>
            </div>
          </VersionField>
          {!localProject ? (
            <VersionField label={t("updates.latestVersion")} description={t("updates.latestVersionHelp")}>
              <VersionValue>{version?.latestVersion || t("updates.notChecked")}</VersionValue>
            </VersionField>
          ) : null}
          <VersionField label={t(localProject ? "updates.projectStatus" : "updates.statusLabel")} description={t(localProject ? "updates.projectStatusHelp" : "updates.statusLabelHelp")}>
            <VersionValue>
              {version?.status ? <span className={cn("size-1.5 shrink-0 rounded-full bg-muted-foreground", version.status === "up_to_date" && "bg-emerald-500", version.status === "update_available" && "bg-amber-500", version.status === "check_failed" && "bg-destructive")} /> : null}
              <span>{version ? (localProject ? t("updates.localStatus") : t(`updates.status.${version.status}`)) : t("common.loading")}</span>
            </VersionValue>
          </VersionField>
          <VersionField label={t(localProject ? "updates.infoUpdatedAt" : "updates.checkedAt")} description={t(localProject ? "updates.infoUpdatedAtHelp" : "updates.checkedAtHelp")}>
            <VersionValue>{version?.checkedAt ? formatDateTime(version.checkedAt, i18n.language) : t("updates.neverChecked")}</VersionValue>
          </VersionField>
        </div>
        {error ? <p className="text-xs leading-5 text-destructive">{error}</p> : null}
      </section>

      {localProject ? <ManagedUpdaterSection /> : null}

      {version?.releaseNotes || version?.releaseUrl ? (
        <section className="space-y-3">
          <div className="flex min-h-8 items-center justify-between gap-3 px-1">
            <div>
              <h3 className="text-sm font-medium tracking-tight">{t(localProject ? "updates.projectNotes" : "updates.releaseNotes")}</h3>
              <p className="mt-1 text-xs leading-5 text-muted-foreground">{t(localProject ? "updates.projectNotesHelp" : "updates.releaseNotesHelp")}</p>
            </div>
            {version.releaseUrl ? (
              <Button type="button" variant="secondary" size="sm" asChild>
                <a href={version.releaseUrl} target="_blank" rel="noreferrer">{t("updates.openRelease")}<ArrowUpRight /></a>
              </Button>
            ) : null}
          </div>
          <div className="min-w-0 rounded-md bg-secondary/35 px-4 py-3">
            <p className="whitespace-pre-wrap break-words text-xs leading-5 text-muted-foreground">
              {version.releaseNotes || t("updates.noReleaseNotes")}
            </p>
          </div>
        </section>
      ) : null}
    </div>
  );
}

function ManagedUpdaterSection() {
  const { t, i18n } = useTranslation();
  const queryClient = useQueryClient();
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [requestedInPage, setRequestedInPage] = useState(false);
  const statusQuery = useQuery({
    queryKey: managedUpdateQueryKey,
    queryFn: getManagedUpdateStatus,
    retry: 3,
    refetchInterval: (query) => {
      const state = query.state.data?.state;
      return state === "queued" || state === "running" ? 2_000 : false;
    },
  });
  const applyMutation = useMutation({
    mutationFn: applyManagedUpdate,
    onSuccess: (status) => {
      setRequestedInPage(true);
      queryClient.setQueryData(managedUpdateQueryKey, status);
    },
  });
  const status = statusQuery.data;
  const updating = status?.state === "queued" || status?.state === "running";
  const refreshReady = requestedInPage && status?.state === "succeeded";
  const requestError = applyMutation.error instanceof Error ? applyMutation.error.message : "";
  const statusError = statusQuery.error instanceof Error ? statusQuery.error.message : "";
  const error = requestError || statusError;
  const timestamp = status?.completedAt ?? status?.startedAt ?? status?.requestedAt;

  return (
    <section className="space-y-3">
      <div className="flex min-h-8 items-center justify-between gap-3 px-1">
        <div>
          <h3 className="text-sm font-medium tracking-tight">{t("updates.webUpdaterTitle")}</h3>
          <p className="mt-1 text-xs leading-5 text-muted-foreground">{t("updates.webUpdaterHelp")}</p>
        </div>
        {refreshReady ? (
          <Button type="button" size="sm" onClick={() => window.location.reload()}><RefreshCw />{t("updates.reloadPage")}</Button>
        ) : (
          <Button type="button" size="sm" disabled={!status?.available || updating || applyMutation.isPending || statusQuery.isPending} onClick={() => setConfirmOpen(true)}>
            {updating || applyMutation.isPending ? <Spinner /> : <Download />}
            {t(updating ? "updates.updating" : "updates.updateNow")}
          </Button>
        )}
      </div>

      <div className="space-y-0">
        <VersionField label={t("updates.webUpdaterStatus")} description={t("updates.webUpdaterStatusHelp")}>
          <VersionValue>
            {status ? <span className={cn("size-1.5 shrink-0 rounded-full bg-muted-foreground", status.state === "succeeded" && "bg-emerald-500", (status.state === "queued" || status.state === "running") && "bg-amber-500", (status.state === "failed" || status.state === "unavailable") && "bg-destructive")} /> : null}
            <span>{status ? t(`updates.managedStatus.${status.state}`) : t("common.loading")}</span>
          </VersionValue>
        </VersionField>
        {timestamp ? (
          <VersionField label={t("updates.webUpdaterTime")} description={t("updates.webUpdaterTimeHelp")}>
            <VersionValue>{formatDateTime(timestamp, i18n.language)}</VersionValue>
          </VersionField>
        ) : null}
        {status?.targetRevision ? (
          <VersionField label={t("updates.targetRevision")} description={t("updates.targetRevisionHelp")}>
            <VersionValue><span className="font-mono">{status.targetRevision.slice(0, 12)}</span></VersionValue>
          </VersionField>
        ) : null}
      </div>

      {status?.message ? <p className={cn("text-xs leading-5 text-muted-foreground", status.state === "failed" && "text-destructive")}>{status.message}</p> : null}
      {error ? <p className="text-xs leading-5 text-destructive">{error}</p> : null}

      <AlertDialog open={confirmOpen} onOpenChange={setConfirmOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("updates.confirmTitle")}</AlertDialogTitle>
            <AlertDialogDescription>{t("updates.confirmDescription")}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("common.cancel")}</AlertDialogCancel>
            <AlertDialogAction onClick={() => applyMutation.mutate()}>{t("updates.confirmAction")}</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  );
}

function VersionField({ label, description, children }: { label: string; description: string; children: ReactNode }) {
  return (
    <div className="min-w-0 py-4">
      <div className="grid min-w-0 gap-2.5 sm:grid-cols-[minmax(0,2fr)_minmax(0,1fr)] sm:items-center sm:gap-8">
        <div className="min-w-0">
          <p className="text-xs font-medium">{label}</p>
          <p className="mt-1 max-w-xl text-xs leading-5 text-muted-foreground">{description}</p>
        </div>
        <div className="min-w-0">{children}</div>
      </div>
    </div>
  );
}

function VersionValue({ children }: { children: ReactNode }) {
  return <div className="flex min-h-8 min-w-0 items-center gap-2 rounded-md bg-secondary/55 px-3 py-1 text-xs font-medium">{children}</div>;
}
