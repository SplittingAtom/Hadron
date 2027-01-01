import { Component, Suspense, useSyncExternalStore, type ReactNode } from "react";
import { useLocation } from "react-router-dom";
import { Button } from "@/components/ui/button";
import { isImportError } from "@/lib/build-watcher";
import { partsState } from "@/lib/page-parts";

interface BoundaryProps {
  /** The path shown. Another one is another try. */
  path: string;
  reload: () => void;
  children: ReactNode;
}

class PageBoundary extends Component<BoundaryProps, { error: unknown; failed: boolean }> {
  state = { error: undefined as unknown, failed: false };

  static getDerivedStateFromError(error: unknown) {
    return { error, failed: true };
  }

  componentDidUpdate(before: BoundaryProps, was: { failed: boolean }) {
    // Not when the new path itself is what failed: that came with this update.
    if (this.state.failed && was.failed && before.path !== this.props.path) {
      this.setState({ error: undefined, failed: false });
    }
  }

  componentDidCatch() {
    document.title = "Page not loaded · Hadron";
  }

  render() {
    if (!this.state.failed) return this.props.children;
    return (
      <div role="alert" className="mx-auto max-w-md space-y-3 px-6 py-12 text-center">
        <h2 className="text-xl font-semibold">This page could not be loaded</h2>
        <p className="text-sm text-muted-foreground">
          {isImportError(this.state.error)
            ? "Part of it did not arrive. Hadron may have been updated since you opened this tab, or the connection was lost."
            : "Something went wrong while showing it. If it happens again after a reload, tell whoever runs Hadron."}
        </p>
        {/* A new try in place would fail the same way: React keeps the failure of a part. */}
        <Button onClick={this.props.reload}>Reload</Button>
      </div>
    );
  }
}

/**
 * Where pages are shown. A page that cannot be, because its part of the build
 * is gone or because it failed while rendering, is replaced by a message, and
 * everything around the area stays. Going to another path tries again.
 *
 * While a page's part is on its way the previous page stays (the router
 * navigates in a transition), or the area is empty when there was none;
 * PageLoading says so when it takes long.
 */
export function PageArea({
  children,
  reload = () => window.location.reload(),
}: {
  children: ReactNode;
  reload?: () => void;
}) {
  const { pathname } = useLocation();
  // Rendering again as a part arrives shows it at once. Left to itself, React
  // holds a page back until 300 ms after the empty area was shown.
  useSyncExternalStore(partsState.subscribe, () => partsState.get().arrived);
  return (
    <PageBoundary path={pathname} reload={reload}>
      <Suspense fallback={null}>{children}</Suspense>
    </PageBoundary>
  );
}
