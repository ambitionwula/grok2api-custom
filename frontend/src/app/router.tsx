import { Navigate, createBrowserRouter } from "react-router-dom";

import { AdminBoundary, AnonymousBoundary, AuthBoundary, UserBoundary } from "@/app/auth-boundary";
import { DeferredAccountsPage, DeferredApiDocsPage, DeferredAppShell, DeferredClientKeysPage, DeferredCreativeConsolePage, DeferredDashboardPage, DeferredGalleryPage, DeferredModelsPage, DeferredRechargeRequestsPage, DeferredRequestAuditsPage, DeferredSettingsPage, DeferredUsersPage, DeferredVideoGalleryPage, DeferredWalletPage } from "@/app/deferred-pages";
import { LoginPage } from "@/features/auth/login-page";

export const router = createBrowserRouter([
  {
    element: <AnonymousBoundary />,
    children: [{ path: "/login", element: <LoginPage /> }],
  },
  {
    element: <AuthBoundary />,
    children: [
      {
        element: <DeferredAppShell />,
        children: [
          { index: true, element: <Navigate to="/dashboard" replace /> },
          { path: "/dashboard", element: <DeferredDashboardPage /> },
          { path: "/creative-console", element: <DeferredCreativeConsolePage /> },
          { path: "/client-keys", element: <DeferredClientKeysPage /> },
          { path: "/gallery", element: <DeferredGalleryPage /> },
          { path: "/video-gallery", element: <DeferredVideoGalleryPage /> },
          { path: "/request-audits", element: <DeferredRequestAuditsPage /> },
          {
            element: <UserBoundary />,
            children: [{ path: "/wallet", element: <DeferredWalletPage /> }],
          },
          {
            element: <AdminBoundary />,
            children: [
              { path: "/accounts", element: <DeferredAccountsPage /> },
              { path: "/users", element: <DeferredUsersPage /> },
              { path: "/recharge-orders", element: <DeferredRechargeRequestsPage /> },
              { path: "/models", element: <DeferredModelsPage /> },
              { path: "/settings", element: <DeferredSettingsPage /> },
              { path: "/docs", element: <Navigate to="/docs/chat/completions" replace /> },
              { path: "/docs/:category/:endpoint", element: <DeferredApiDocsPage /> },
            ],
          },
        ],
      },
    ],
  },
  { path: "*", element: <Navigate to="/dashboard" replace /> },
]);
