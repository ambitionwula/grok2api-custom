import { apiRequest, managementApiPath } from "@/shared/api/client";
import { createObjectDecoder, hasShape, isBoolean, isOneOf, isString, type ValueValidator } from "@/shared/api/decoder";

export type SystemInfoDTO = {
  publicApiBaseURL: string;
  creativeFeatures: {
    chatEnabled: boolean;
    imageEnabled: boolean;
    videoEnabled: boolean;
  };
};

const decodeSystemInfo = createObjectDecoder<SystemInfoDTO>("system info", {
  publicApiBaseURL: isString,
  creativeFeatures: hasShape({
    chatEnabled: isBoolean,
    imageEnabled: isBoolean,
    videoEnabled: isBoolean,
  }),
});

export function getSystemInfo(): Promise<SystemInfoDTO> {
  return apiRequest(managementApiPath("/system"), {}, decodeSystemInfo);
}

export type UpdateStatus = "unchecked" | "up_to_date" | "update_available" | "check_failed";
export type UpdateMode = "remote" | "local";

export type VersionInfoDTO = {
  mode: UpdateMode;
  projectName: string;
  currentVersion: string;
  latestVersion: string;
  updateAvailable: boolean;
  status: UpdateStatus;
  checkedAt: string | null;
  releaseUrl: string;
  releaseNotes: string;
  error: string;
};

const isNullableString: ValueValidator = (value) => value === null || isString(value);
const decodeVersionInfo = createObjectDecoder<VersionInfoDTO>("version info", {
  mode: isOneOf("remote", "local"),
  projectName: isString,
  currentVersion: isString,
  latestVersion: isString,
  updateAvailable: isBoolean,
  status: isOneOf("unchecked", "up_to_date", "update_available", "check_failed"),
  checkedAt: isNullableString,
  releaseUrl: isString,
  releaseNotes: isString,
  error: isString,
});

export function getVersionInfo(): Promise<VersionInfoDTO> {
  return apiRequest("/api/admin/v1/system/version", {}, decodeVersionInfo);
}

export function checkForUpdates(): Promise<VersionInfoDTO> {
  return apiRequest("/api/admin/v1/system/update/check", { method: "POST" }, decodeVersionInfo);
}

export type ManagedUpdateState = "unavailable" | "idle" | "queued" | "running" | "succeeded" | "failed";

export type ManagedUpdateStatusDTO = {
  available: boolean;
  state: ManagedUpdateState;
  requestedAt: string | null;
  startedAt: string | null;
  completedAt: string | null;
  currentRevision: string;
  targetRevision: string;
  message: string;
};

const decodeManagedUpdateStatus = createObjectDecoder<ManagedUpdateStatusDTO>("managed update status", {
  available: isBoolean,
  state: isOneOf("unavailable", "idle", "queued", "running", "succeeded", "failed"),
  requestedAt: isNullableString,
  startedAt: isNullableString,
  completedAt: isNullableString,
  currentRevision: isString,
  targetRevision: isString,
  message: isString,
});

export function getManagedUpdateStatus(): Promise<ManagedUpdateStatusDTO> {
  return apiRequest("/api/admin/v1/system/update/status", {}, decodeManagedUpdateStatus);
}

export function applyManagedUpdate(): Promise<ManagedUpdateStatusDTO> {
  return apiRequest("/api/admin/v1/system/update/apply", { method: "POST", body: {} }, decodeManagedUpdateStatus);
}
