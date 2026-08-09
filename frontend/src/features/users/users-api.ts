import { apiRequest, type PaginatedDTO } from "@/shared/api/client";
import { createObjectDecoder, createPaginatedDecoder, decodeBooleanResult, hasShape, isBoolean, isNumber, isOptional, isString } from "@/shared/api/decoder";
import type { SortOrder } from "@/shared/lib/table-sort";

export type BillingUserDTO = {
  id: string;
  username: string;
  displayName: string;
  remark: string;
  enabled: boolean;
  clientKeyId: string;
  clientKeyPrefix: string;
  creditUsdTicks: number;
  billedUsageUsdTicks: number;
  reservedUsageUsdTicks: number;
  remainingUsdTicks: number;
  lastUsedAt?: string;
  createdAt: string;
  updatedAt: string;
};

export type CreateBillingUserInput = {
  username: string;
  displayName: string;
  remark: string;
  password: string;
  enabled: boolean;
  initialBalanceUsdTicks: number;
  rpmLimit: number;
  maxConcurrent: number;
};

export type UpdateBillingUserInput = {
  displayName: string;
  remark: string;
  password?: string;
  enabled: boolean;
};

const userValidator = hasShape({
  id: isString,
  username: isString,
  displayName: isString,
  remark: isString,
  enabled: isBoolean,
  clientKeyId: isString,
  clientKeyPrefix: isString,
  creditUsdTicks: isNumber,
  billedUsageUsdTicks: isNumber,
  reservedUsageUsdTicks: isNumber,
  remainingUsdTicks: isNumber,
  lastUsedAt: isOptional(isString),
  createdAt: isString,
  updatedAt: isString,
});

const decodeUser = createObjectDecoder<BillingUserDTO>("billing user", {
  id: isString,
  username: isString,
  displayName: isString,
  remark: isString,
  enabled: isBoolean,
  clientKeyId: isString,
  clientKeyPrefix: isString,
  creditUsdTicks: isNumber,
  billedUsageUsdTicks: isNumber,
  reservedUsageUsdTicks: isNumber,
  remainingUsdTicks: isNumber,
  lastUsedAt: isOptional(isString),
  createdAt: isString,
  updatedAt: isString,
});

const decodeUsers = createPaginatedDecoder<BillingUserDTO>(userValidator);
const decodeCreated = createObjectDecoder<{ user: BillingUserDTO; secret: string }>("created billing user", { user: userValidator, secret: isString });
const decodeSecret = createObjectDecoder<{ secret: string }>("billing user secret", { secret: isString });

export function listBillingUsers(input: { page: number; pageSize: number; search?: string; status?: string; sortBy?: string; sortOrder?: SortOrder }): Promise<PaginatedDTO<BillingUserDTO>> {
  const query = new URLSearchParams({ page: String(input.page), pageSize: String(input.pageSize) });
  if (input.search) query.set("search", input.search);
  if (input.status) query.set("status", input.status);
  if (input.sortBy && input.sortOrder) {
    query.set("sortBy", input.sortBy);
    query.set("sortOrder", input.sortOrder);
  }
  return apiRequest(`/api/admin/v1/users?${query}`, {}, decodeUsers);
}

export function createBillingUser(input: CreateBillingUserInput): Promise<{ user: BillingUserDTO; secret: string }> {
  return apiRequest("/api/admin/v1/users", { method: "POST", body: input }, decodeCreated);
}

export function updateBillingUser(id: string, input: UpdateBillingUserInput): Promise<BillingUserDTO> {
  return apiRequest(`/api/admin/v1/users/${id}`, { method: "PATCH", body: input }, decodeUser);
}

export function adjustBillingUserBalance(id: string, deltaUsdTicks: number): Promise<BillingUserDTO> {
  return apiRequest(`/api/admin/v1/users/${id}/balance`, { method: "POST", body: { deltaUsdTicks } }, decodeUser);
}

export function getBillingUserSecret(id: string): Promise<{ secret: string }> {
  return apiRequest(`/api/admin/v1/users/${id}/secret`, {}, decodeSecret);
}

export function deleteBillingUser(id: string): Promise<{ deleted: boolean }> {
  return apiRequest(`/api/admin/v1/users/${id}`, { method: "DELETE" }, decodeBooleanResult<{ deleted: boolean }>("deleted"));
}
