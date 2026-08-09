import { apiRequest, type PaginatedDTO } from "@/shared/api/client";
import { createObjectDecoder, createPaginatedDecoder, hasShape, isArrayOf, isBoolean, isNumber, isOptional, isRecordOf, isString } from "@/shared/api/decoder";
import type { SortOrder } from "@/shared/lib/table-sort";

export type RechargeStatus = "pending" | "success" | "failed";

export type PaymentMethodDTO = {
  name: string;
  type: string;
};

export type RechargeOrderDTO = {
  id: string;
  userId?: string;
  username?: string;
  userDisplayName?: string;
  tradeNo: string;
  creditUsdTicks: number;
  paymentAmountMinor: number;
  currency: string;
  paymentProvider: string;
  paymentMethod: string;
  providerTradeNo?: string;
  status: RechargeStatus;
  createdAt: string;
  completedAt?: string;
};

export type WalletDTO = {
  creditUsdTicks: number;
  billedUsageUsdTicks: number;
  reservedUsageUsdTicks: number;
  remainingUsdTicks: number;
  recharges: RechargeOrderDTO[];
  payment: {
    enabled: boolean;
    currency: string;
    unitPriceMinor: number;
    minTopUpUsdTicks: number;
    methods: PaymentMethodDTO[];
  };
};

export type PaymentSubmissionDTO = {
  order: RechargeOrderDTO;
  gatewayUrl: string;
  form: Record<string, string>;
};

const statusValidator = (value: unknown): value is RechargeStatus => value === "pending" || value === "success" || value === "failed";
const methodValidator = hasShape({ name: isString, type: isString });
const orderValidator = hasShape({
  id: isString,
  userId: isOptional(isString),
  username: isOptional(isString),
  userDisplayName: isOptional(isString),
  tradeNo: isString,
  creditUsdTicks: isNumber,
  paymentAmountMinor: isNumber,
  currency: isString,
  paymentProvider: isString,
  paymentMethod: isString,
  providerTradeNo: isOptional(isString),
  status: statusValidator,
  createdAt: isString,
  completedAt: isOptional(isString),
});

const decodeWallet = createObjectDecoder<WalletDTO>("wallet", {
  creditUsdTicks: isNumber,
  billedUsageUsdTicks: isNumber,
  reservedUsageUsdTicks: isNumber,
  remainingUsdTicks: isNumber,
  recharges: isArrayOf(orderValidator),
  payment: hasShape({
    enabled: isBoolean,
    currency: isString,
    unitPriceMinor: isNumber,
    minTopUpUsdTicks: isNumber,
    methods: isArrayOf(methodValidator),
  }),
});

const decodePaymentSubmission = createObjectDecoder<PaymentSubmissionDTO>("payment submission", {
  order: orderValidator,
  gatewayUrl: isString,
  form: isRecordOf(isString),
});

const decodeOrder = createObjectDecoder<RechargeOrderDTO>("recharge order", {
  id: isString,
  userId: isOptional(isString),
  username: isOptional(isString),
  userDisplayName: isOptional(isString),
  tradeNo: isString,
  creditUsdTicks: isNumber,
  paymentAmountMinor: isNumber,
  currency: isString,
  paymentProvider: isString,
  paymentMethod: isString,
  providerTradeNo: isOptional(isString),
  status: statusValidator,
  createdAt: isString,
  completedAt: isOptional(isString),
});

const decodeOrders = createPaginatedDecoder<RechargeOrderDTO>(orderValidator);

export function getWallet(): Promise<WalletDTO> {
  return apiRequest("/api/user/v1/wallet", {}, decodeWallet);
}

export function createPayment(amountUsdTicks: number, method: string): Promise<PaymentSubmissionDTO> {
  return apiRequest("/api/user/v1/wallet/payments", { method: "POST", body: { amountUsdTicks, method } }, decodePaymentSubmission);
}

export function listRechargeOrders(input: { page: number; pageSize: number; search?: string; status?: string; sortBy?: string; sortOrder?: SortOrder }): Promise<PaginatedDTO<RechargeOrderDTO>> {
  const query = new URLSearchParams({ page: String(input.page), pageSize: String(input.pageSize) });
  if (input.search) query.set("search", input.search);
  if (input.status) query.set("status", input.status);
  if (input.sortBy && input.sortOrder) {
    query.set("sortBy", input.sortBy);
    query.set("sortOrder", input.sortOrder);
  }
  return apiRequest("/api/admin/v1/recharge-orders?" + query, {}, decodeOrders);
}

export function completeRechargeOrder(id: string): Promise<RechargeOrderDTO> {
  return apiRequest("/api/admin/v1/recharge-orders/" + id + "/complete", { method: "POST", body: {} }, decodeOrder);
}
