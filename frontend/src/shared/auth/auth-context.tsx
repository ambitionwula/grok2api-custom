import { useCallback, useEffect, useState, type ReactNode } from "react";
import { useQueryClient } from "@tanstack/react-query";

import {
  ApiError,
  apiRequest,
  decodeAdminDTO,
  decodeUserDTO,
  decodeLoggedOut,
  decodeLoginResponseDTO,
  decodeUserLoginResponseDTO,
  getAuthRole,
  refreshAccessTokenForRole,
  setAccessToken,
  setAuthRole,
  subscribeSessionInvalidated,
  type AuthRole,
  type SessionPrincipalDTO,
} from "@/shared/api/client";
import { AuthContext, type AuthStatus } from "@/shared/auth/auth-state";

const authRoles: readonly AuthRole[] = ["admin", "user"];

async function clearRefreshSessions(): Promise<void> {
  await Promise.all(authRoles.map((role) => apiRequest(`/api/${role}/v1/auth/logout`, {
    method: "POST",
    body: {},
    authenticated: false,
    retryAuth: false,
  }, decodeLoggedOut)));
}

export function AuthProvider({ children }: { children: ReactNode }) {
  const queryClient = useQueryClient();
  const [principal, setPrincipal] = useState<SessionPrincipalDTO | null>(null);
  const [status, setStatus] = useState<AuthStatus>("restoring");

  const restoreSession = useCallback(async (): Promise<void> => {
    setStatus("restoring");
    setPrincipal(null);
    setAccessToken(null);
    setAuthRole(null);
    let unavailable = false;

    for (const role of authRoles) {
      const refreshResult = await refreshAccessTokenForRole(role);
      if (refreshResult === "invalid") continue;
      if (refreshResult === "unavailable") {
        unavailable = true;
        continue;
      }

      try {
        if (role === "admin") {
          const value = await apiRequest("/api/admin/v1/me", { retryAuth: false }, decodeAdminDTO);
          queryClient.clear();
          setPrincipal({ role, ...value });
        } else {
          const value = await apiRequest("/api/user/v1/me", { retryAuth: false }, decodeUserDTO);
          queryClient.clear();
          setPrincipal({ role, ...value });
        }
        setStatus("authenticated");
        return;
      } catch (error) {
        setAccessToken(null);
        setAuthRole(null);
        if (!(error instanceof ApiError && error.status === 401)) unavailable = true;
      }
    }

    setStatus(unavailable ? "unavailable" : "anonymous");
  }, [queryClient]);

  useEffect(() => {
    const unsubscribe = subscribeSessionInvalidated(() => {
      setPrincipal(null);
      queryClient.clear();
      setStatus("anonymous");
    });

    const restoreTimer = window.setTimeout(() => {
      void restoreSession();
    }, 0);

    return () => {
      window.clearTimeout(restoreTimer);
      unsubscribe();
    };
  }, [queryClient, restoreSession]);

  async function login(username: string, password: string): Promise<void> {
    await clearRefreshSessions();
    setAccessToken(null);
    setAuthRole(null);

    try {
      const response = await apiRequest("/api/admin/v1/auth/login", {
        method: "POST", body: { username, password }, authenticated: false, retryAuth: false,
      }, decodeLoginResponseDTO);
      queryClient.clear();
      setAuthRole("admin");
      setAccessToken(response.tokens.accessToken);
      setPrincipal({ role: "admin", ...response.admin });
      setStatus("authenticated");
      return;
    } catch (error) {
      if (!(error instanceof ApiError) || error.status !== 401) throw error;
    }

    const response = await apiRequest("/api/user/v1/auth/login", {
      method: "POST",
      body: { username, password },
      authenticated: false,
      retryAuth: false,
    }, decodeUserLoginResponseDTO);
    queryClient.clear();
    setAuthRole("user");
    setAccessToken(response.tokens.accessToken);
    setPrincipal({ role: "user", ...response.user });
    setStatus("authenticated");
  }

  async function register(username: string, password: string): Promise<void> {
    await clearRefreshSessions();
    setAccessToken(null);
    setAuthRole(null);
    const response = await apiRequest("/api/user/v1/auth/register", {
      method: "POST",
      body: { username, password },
      authenticated: false,
      retryAuth: false,
    }, decodeUserLoginResponseDTO);
    queryClient.clear();
    setAuthRole("user");
    setAccessToken(response.tokens.accessToken);
    setPrincipal({ role: "user", ...response.user });
    setStatus("authenticated");
  }

  async function logout(): Promise<void> {
    try {
      await clearRefreshSessions();
    } finally {
      setAccessToken(null);
      setAuthRole(null);
      setPrincipal(null);
      queryClient.clear();
      setStatus("anonymous");
    }
  }

  async function changePassword(currentPassword: string, newPassword: string): Promise<void> {
    const role = getAuthRole();
    if (!role) return;
    await apiRequest(`/api/${role}/v1/me/password`, {
      method: "PUT",
      body: { currentPassword, newPassword },
    }, () => undefined);
  }

  return (
    <AuthContext.Provider value={{ principal, role: principal?.role ?? getAuthRole(), status, retryRestore: restoreSession, login, register, logout, changePassword }}>
      {children}
    </AuthContext.Provider>
  );
}
