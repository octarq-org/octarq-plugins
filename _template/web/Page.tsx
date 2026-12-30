import { useEffect, useState } from "react";
import {
  PageShell,
  PageCard,
  Skeleton,
  LoadFailure,
  useTranslation,
} from "@octarq/plugin-sdk";

interface Ping {
  message: string;
  time: string;
}

export default function MyPluginPage() {
  const { t } = useTranslation();
  const [ping, setPing] = useState<Ping | null>(null);
  const [status, setStatus] = useState<number | null>(null);
  const [loadError, setLoadError] = useState<unknown>(null);

  const load = () => {
    fetch("/api/myplugin/ping", { credentials: "same-origin" })
      .then((res) => {
        if (!res.ok) {
          setStatus(res.status);
          setLoadError(
            res.status === 401 || res.status === 429 || res.status >= 500
              ? null
              : new Error(res.statusText || `HTTP ${res.status}`),
          );
          return null;
        }
        setStatus(null);
        setLoadError(null);
        return res.json() as Promise<Ping>;
      })
      .then((data) => data && setPing(data))
      .catch((err: unknown) => {
        setStatus(0);
        setLoadError(err);
      });
  };

  useEffect(() => {
    load();
  }, []);

  if (status !== null) {
    return (
      <PageShell title={t("myplugin.pageTitle", "My Plugin")}>
        <LoadFailure
          error={loadError}
          status={status}
          feature={t("myplugin.feature", "My Plugin")}
          description={t("myplugin.description", "A starter Octarq plugin.")}
          onRetry={load}
        />
      </PageShell>
    );
  }

  return (
    <PageShell
      title={t("myplugin.pageTitle", "My Plugin")}
      description={t("myplugin.pageDesc", "A starter full-stack Octarq plugin.")}
    >
      <PageCard className="mt-6 p-6">
        {ping ? (
          <div className="space-y-1 text-sm">
            <p className="text-foreground">{ping.message}</p>
            <p className="text-muted-foreground">{ping.time}</p>
          </div>
        ) : (
          <div
            role="status"
            aria-busy="true"
            aria-label={t("myplugin.loading", "Loading…")}
            className="space-y-1"
          >
            <Skeleton className="h-5 w-48" />
            <Skeleton className="h-5 w-32" />
          </div>
        )}
      </PageCard>
    </PageShell>
  );
}
