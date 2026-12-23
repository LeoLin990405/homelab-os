import React, { Suspense, lazy } from "react";
import ReactDOM from "react-dom/client";
import App from "./App";
import { ErrorBoundary } from "./components/ErrorBoundary";

const SpeedHostApp = lazy(() => import("./SpeedHostApp").then((m) => ({ default: m.SpeedHostApp })));

const isSpeedHost = window.location.hostname.startsWith("speed.");

ReactDOM.createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    <ErrorBoundary>
      {isSpeedHost ? (
        <Suspense fallback={<div className="min-h-dvh w-full bg-[var(--u5-canvas)]" />}>
          <SpeedHostApp />
        </Suspense>
      ) : (
        <App />
      )}
    </ErrorBoundary>
  </React.StrictMode>,
);
