import { lazy, StrictMode, Suspense } from "react";
import { createRoot } from "react-dom/client";
import "./index.css";
import { startAutoUpdate } from "./lib/autoUpdate";

const App = lazy(() => import("./App"));
const MemberPortal = lazy(() => import("./components/MemberPortal"));

const isMemberPortalRoute =
  window.location.pathname === "/me" || window.location.pathname === "/me/";

if (!isMemberPortalRoute) {
  startAutoUpdate();
}

const fallback = (
  <div className="flex h-dvh w-full items-center justify-center bg-[#edf2fa] text-[13px] font-medium text-[#3d4350]">
    正在加载…
  </div>
);

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <Suspense fallback={fallback}>
      {isMemberPortalRoute ? <MemberPortal /> : <App />}
    </Suspense>
  </StrictMode>,
);
