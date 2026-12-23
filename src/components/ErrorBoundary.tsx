import { tr } from "../i18n/index.ts";
import React from "react";

interface ErrorBoundaryProps {
  children: React.ReactNode;
  resetKey?: string;
}

interface ErrorBoundaryState {
  hasError: boolean;
  message: string;
  lastResetKey?: string;
}

export class ErrorBoundary extends React.Component<ErrorBoundaryProps, ErrorBoundaryState> {
  state: ErrorBoundaryState = { hasError: false, message: "", lastResetKey: undefined };

  static getDerivedStateFromError(error: unknown): Partial<ErrorBoundaryState> {
    const msg = error instanceof Error ? error.message : String(error || tr("未知渲染异常"));
    return { hasError: true, message: msg };
  }

  static getDerivedStateFromProps(props: ErrorBoundaryProps, state: ErrorBoundaryState): Partial<ErrorBoundaryState> | null {
    if (props.resetKey !== state.lastResetKey) {
      return state.hasError
        ? { hasError: false, message: "", lastResetKey: props.resetKey }
        : { lastResetKey: props.resetKey };
    }
    return null;
  }

  componentDidCatch(error: unknown) {
    console.error("[HomeLab ErrorBoundary]", error);
  }

  handleReload = () => {
    window.location.reload();
  };

  handleReset = () => {
    this.setState({ hasError: false, message: "" });
  };

  render() {
    if (!this.state.hasError) {
      return this.props.children;
    }
    return (
      <div className="flex min-h-[50vh] items-center justify-center px-4 py-12">
        <div className="ui-panel w-full max-w-md p-6 text-center">
          <div className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">{tr("页面渲染异常")}</div>
          <div className="mt-2 break-words rounded-[var(--u5-r-sm)] bg-[var(--u5-subtle)] px-3 py-2 font-code text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
            {this.state.message}
          </div>
          <div className="mt-4 flex items-center justify-center gap-2.5">
            <button
              type="button"
              onClick={this.handleReset}
              className="u5-btn u5-btn-secondary"
            >
              {tr("重试当前页")}
            </button>
            <button
              type="button"
              onClick={this.handleReload}
              className="u5-btn u5-btn-primary"
            >
              {tr("重新加载页面")}
            </button>
          </div>
        </div>
      </div>
    );
  }
}
