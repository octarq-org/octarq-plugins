import {
  ApiError,
  Badge,
  Button,
  confirmDialog,
  Field,
  Input,
  ListSkeleton,
  LoadFailure,
  Modal,
  PageCard,
  PageRow,
  PageRows,
  PageSection,
  PageShell,
  Select,
  Separator,
  Table,
  TBody,
  TD,
  TH,
  THead,
  TR,
  TablePagination,
  Textarea,
  toast,
  useTranslation,
} from "@octarq/plugin-sdk";
import { Loader2 } from "lucide-react";
import { Fragment, useCallback, useEffect, useMemo, useState } from "react";
import {
  gatewayApi,
  type BackendPresetDTO,
  type LLMProviderDTO,
  type LLMProviderInput,
  type ModelPriceDTO,
} from "./api";
import { filterModelPrices, formatPrice, modelId, paginatePrices, priceRowKey, PRICE_PAGE_SIZE } from "./priceList";

type Draft = LLMProviderInput & { id?: number };

const emptyDraft: Draft = {
  slug: "",
  name: "",
  backend: "",
  apiKey: "",
  chatUrl: "",
  responsesUrl: "",
  anthropicUrl: "",
  geminiUrl: "",
  headersJson: "",
  model: "",
  cheapModel: "",
};

function summarizeEndpoints(p: LLMProviderDTO): string {
  const urls = [p.chatUrl, p.responsesUrl, p.anthropicUrl, p.geminiUrl].filter(Boolean);
  const parts = [p.backend];
  if (p.slug) parts.push(`slug:${p.slug}`);
  if (p.model) parts.push(p.model);
  if (urls.length > 0) parts.push(urls[0]);
  return parts.join(" · ");
}

export function GatewaySettings() {
  const { t } = useTranslation();
  const [providers, setProviders] = useState<LLMProviderDTO[]>([]);
  const [prices, setPrices] = useState<ModelPriceDTO[]>([]);
  const [backends, setBackends] = useState<string[]>([]);
  const [presets, setPresets] = useState<BackendPresetDTO[]>([]);
  const [loaded, setLoaded] = useState(false);
  const [loadStatus, setLoadStatus] = useState<number | null>(null);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [busy, setBusy] = useState(false);
  const [testingId, setTestingId] = useState<number | null>(null);
  const [models, setModels] = useState<string[]>([]);
  const [modelsBusy, setModelsBusy] = useState(false);
  const [modelsFailed, setModelsFailed] = useState(false);
  const [priceQuery, setPriceQuery] = useState("");
  const [priceProvider, setPriceProvider] = useState("all");
  const [pricePage, setPricePage] = useState(1);
  const [pricePageSize, setPricePageSize] = useState(PRICE_PAGE_SIZE);

  const load = useCallback(async () => {
    try {
      const [nextProviders, nextPrices, nextBackendRes] = await Promise.all([
        gatewayApi.listProviders(),
        gatewayApi.listPrices(),
        gatewayApi.listBackends(),
      ]);
      setProviders(nextProviders);
      setPrices(nextPrices);
      setBackends(nextBackendRes.backends);
      setPresets(nextBackendRes.presets);
      setLoadStatus(null);
    } catch (err: unknown) {
      setLoadStatus(err instanceof ApiError ? err.status : 0);
    } finally {
      setLoaded(true);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const presetById = useMemo(() => {
    const map = new Map<string, BackendPresetDTO>();
    for (const preset of presets) {
      map.set(preset.id, preset);
    }
    return map;
  }, [presets]);

  const loadModels = useCallback(async (next: Draft) => {
    if (!next.backend) return;
    setModelsBusy(true);
    setModelsFailed(false);
    try {
      const rows = await gatewayApi.discoverModels({
        ...(next.id ? { providerId: next.id } : {}),
        backend: next.backend,
        chatUrl: next.chatUrl?.trim() ?? "",
        anthropicUrl: next.anthropicUrl?.trim() ?? "",
        ...(next.apiKey?.trim() ? { apiKey: next.apiKey.trim() } : {}),
      });
      setModels(rows.map((row) => row.id));
      setModelsFailed(rows.length === 0);
    } catch {
      setModels([]);
      setModelsFailed(true);
    } finally {
      setModelsBusy(false);
    }
  }, []);

  const openDraft = (next: Draft) => {
    setModels([]);
    setModelsFailed(false);
    setDraft(next);
    if (next.id) void loadModels(next);
  };

  const applyBackendPreset = (backend: string) => {
    setDraft((prev) => {
      if (!prev) return prev;
      const preset = presetById.get(backend);
      if (!preset) {
        return { ...prev, backend };
      }
      return {
        ...prev,
        backend,
        chatUrl: preset.chatUrl ?? "",
        responsesUrl: preset.responsesUrl ?? "",
        anthropicUrl: preset.anthropicUrl ?? "",
        geminiUrl: preset.geminiUrl ?? "",
      };
    });
  };

  const modelOptions = (current: string | undefined) => {
    const names = [...models];
    if (current && !names.includes(current)) names.unshift(current);
    return names.map((name) => ({ value: name, label: name }));
  };

  const save = async () => {
    if (!draft) return;
    setBusy(true);
    try {
      const body: LLMProviderInput = {
        slug: draft.slug?.trim() ?? "",
        name: draft.name.trim(),
        backend: draft.backend,
        chatUrl: draft.chatUrl?.trim() ?? "",
        responsesUrl: draft.responsesUrl?.trim() ?? "",
        anthropicUrl: draft.anthropicUrl?.trim() ?? "",
        geminiUrl: draft.geminiUrl?.trim() ?? "",
        headersJson: draft.headersJson?.trim() ?? "",
        model: draft.model?.trim() ?? "",
        cheapModel: draft.cheapModel?.trim() ?? "",
        ...(draft.apiKey?.trim() ? { apiKey: draft.apiKey.trim() } : {}),
      };
      if (draft.id) await gatewayApi.updateProvider(draft.id, body);
      else await gatewayApi.createProvider(body);
      setDraft(null);
      toast(t("llmgateway.saved", "Saved."));
      await load();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t("llmgateway.saveFailed", "The change did not save."));
    } finally {
      setBusy(false);
    }
  };

  const testProvider = async (provider: LLMProviderDTO) => {
    setTestingId(provider.id);
    try {
      const r = await gatewayApi.testProvider(provider.id);
      toast(t("llmgateway.testOk", "The provider answered with {{model}}.").replace("{{model}}", r.model));
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t("llmgateway.testFailed", "The test call failed."));
    } finally {
      setTestingId((prev) => (prev === provider.id ? null : prev));
    }
  };

  const deleteProvider = async (provider: LLMProviderDTO) => {
    const ok = await confirmDialog({
      title: t("llmgateway.confirmDeleteTitle", "Delete provider"),
      message: t("llmgateway.confirmDeleteMessage", "Delete provider \"{{name}}\"? Requests that use this provider will fail.").replace(
        "{{name}}",
        provider.name,
      ),
      confirmLabel: t("llmgateway.actionDelete", "Delete"),
      cancelLabel: t("llmgateway.cancel", "Cancel"),
      danger: true,
    });
    if (!ok) return;
    try {
      await gatewayApi.deleteProvider(provider.id);
      await load();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t("llmgateway.deleteFailed", "The delete failed."));
    }
  };

  const priceProviders = useMemo(() => {
    const seen = new Set<string>();
    for (const row of prices) if (row.providerId) seen.add(row.providerId);
    return [...seen].sort();
  }, [prices]);

  const filteredPrices = useMemo(
    () => filterModelPrices(prices, priceQuery, priceProvider),
    [prices, priceProvider, priceQuery],
  );

  const pricePages = paginatePrices(filteredPrices, pricePage, pricePageSize);
  const visiblePrices = pricePages.rows;

  const backendOptions = useMemo(() => {
    return backends.map((id) => {
      const preset = presetById.get(id);
      return { value: id, label: preset ? `${preset.name} (${preset.id})` : id };
    });
  }, [backends, presetById]);

  if (loadStatus !== null) {
    return (
      <PageShell
        title={t("llmgateway.title", "Model Gateway")}
        description={t(
          "llmgateway.subtitle",
          "Connect workspace model providers, native protocol endpoints, and inspect model prices.",
        )}
      >
        <LoadFailure
          status={loadStatus}
          feature="Model Gateway"
          description={t("llmgateway.loadFailed", "The gateway settings did not load. Reload the page.")}
          onRetry={() => void load()}
        />
      </PageShell>
    );
  }

  return (
    <PageShell
      title={t("llmgateway.title", "Model Gateway")}
      description={t(
        "llmgateway.subtitle",
        "Connect workspace model providers, native protocol endpoints, and inspect model prices.",
      )}
    >
      <PageSection
        title={t("llmgateway.providersTitle", "Providers")}
        description={t(
          "llmgateway.providersDesc",
          "A provider holds the preset backend, routing slug, protocol URLs, and sealed API key.",
        )}
        action={
          <Button size="sm" onClick={() => openDraft({ ...emptyDraft })}>
            {t("llmgateway.addProvider", "Add provider")}
          </Button>
        }
      >
        {!loaded ? (
          <ListSkeleton rows={3} ariaLabel={t("llmgateway.loadingProviders", "Loading providers…")} />
        ) : providers.length === 0 ? (
          <PageCard>
            <p className="text-sm text-muted-foreground">
              {t("llmgateway.noProviders", "No provider yet. Add one to start.")}
            </p>
          </PageCard>
        ) : (
          <PageRows>
            {providers.map((p, idx) => (
              <Fragment key={p.id}>
                {idx > 0 && <Separator />}
                <PageRow
                  title={
                    <span className="flex items-center gap-2">
                      <span>{p.name}</span>
                      {p.isDefault && <Badge>{t("llmgateway.badgeDefault", "Default")}</Badge>}
                    </span>
                  }
                  description={summarizeEndpoints(p)}
                  control={
                    <div className="flex flex-wrap items-center gap-1.5">
                      {!p.isDefault && (
                        <Button
                          size="sm"
                          variant="outline"
                          onClick={() => void gatewayApi.setDefaultProvider(p.id).then(load)}
                        >
                          {t("llmgateway.actionDefault", "Make default")}
                        </Button>
                      )}
                      <Button
                        size="sm"
                        variant="outline"
                        disabled={testingId === p.id}
                        onClick={() => void testProvider(p)}
                      >
                        {testingId === p.id ? (
                          <>
                            <Loader2 className="h-3.5 w-3.5 animate-spin" aria-hidden="true" />
                            {t("llmgateway.actionTesting", "Testing…")}
                          </>
                        ) : (
                          t("llmgateway.actionTest", "Test")
                        )}
                      </Button>
                      <Button
                        size="sm"
                        variant="outline"
                        onClick={() =>
                          openDraft({
                            id: p.id,
                            slug: p.slug,
                            name: p.name,
                            backend: p.backend,
                            chatUrl: p.chatUrl,
                            responsesUrl: p.responsesUrl,
                            anthropicUrl: p.anthropicUrl,
                            geminiUrl: p.geminiUrl,
                            headersJson: p.headersJson,
                            model: p.model,
                            cheapModel: p.cheapModel,
                            apiKey: "",
                          })
                        }
                      >
                        {t("llmgateway.actionEdit", "Edit")}
                      </Button>
                      <Button size="sm" variant="ghost" onClick={() => void deleteProvider(p)}>
                        {t("llmgateway.actionDelete", "Delete")}
                      </Button>
                    </div>
                  }
                />
              </Fragment>
            ))}
          </PageRows>
        )}
      </PageSection>

      <PageSection
        title={t("llmgateway.pricesTitle", "Model prices")}
        description={t(
          "llmgateway.pricesDesc",
          "Prices come from the models.dev dataset. The gateway refreshes them every 24 hours.",
        )}
      >
        {!loaded ? (
          <ListSkeleton rows={4} ariaLabel={t("llmgateway.loadingPrices", "Loading model prices…")} />
        ) : prices.length === 0 ? (
          <PageCard>
            <p className="text-sm text-muted-foreground">
              {t("llmgateway.noPrices", "The pricing dataset lists no billable model.")}
            </p>
          </PageCard>
        ) : (
          <>
            <div className="mb-3 flex flex-wrap items-center gap-2">
              <Input
                value={priceQuery}
                onChange={(e) => {
                  setPriceQuery(e.target.value);
                  setPricePage(1);
                }}
                placeholder={t("llmgateway.pricesSearch", "Search models")}
                aria-label={t("llmgateway.pricesSearch", "Search models")}
                className="h-9 max-w-xs flex-1"
              />
              <Select
                aria-label={t("llmgateway.pricesProvider", "Provider")}
                value={priceProvider}
                onValueChange={(v) => {
                  setPriceProvider(v);
                  setPricePage(1);
                }}
                options={[
                  { value: "all", label: t("llmgateway.pricesAllProviders", "All providers") },
                  ...priceProviders.map((id) => ({ value: id, label: id })),
                ]}
                className="h-9 w-44 shrink-0"
              />
              <span className="text-xs text-muted-foreground">
                {t("llmgateway.pricesShown", "{{shown}} of {{total}} models")
                  .replace("{{shown}}", String(filteredPrices.length))
                  .replace("{{total}}", String(prices.length))}
              </span>
            </div>
            {filteredPrices.length === 0 ? (
              <PageCard>
                <p className="text-sm text-muted-foreground">
                  {t("llmgateway.noPriceMatches", "No model matches the filter.")}
                </p>
              </PageCard>
            ) : (
              <div className="overflow-x-auto rounded-[var(--radius)] border border-border bg-card">
                <Table aria-label={t("llmgateway.pricesTitle", "Model prices")}>
                  <THead>
                    <TR>
                      <TH className="whitespace-nowrap">{t("llmgateway.priceModel", "Model")}</TH>
                      <TH className="hidden whitespace-nowrap sm:table-cell">{t("llmgateway.priceName", "Name")}</TH>
                      <TH className="whitespace-nowrap text-right">{t("llmgateway.priceInput", "Input")}</TH>
                      <TH className="whitespace-nowrap text-right">{t("llmgateway.priceCacheRead", "Cache read")}</TH>
                      <TH className="hidden whitespace-nowrap text-right md:table-cell">
                        {t("llmgateway.priceCacheWrite", "Cache write")}
                      </TH>
                      <TH className="whitespace-nowrap text-right">{t("llmgateway.priceOutput", "Output")}</TH>
                      <TH className="hidden whitespace-nowrap text-right md:table-cell">
                        {t("llmgateway.priceReasoning", "Reasoning")}
                      </TH>
                    </TR>
                  </THead>
                  <TBody>
                    {visiblePrices.map((row) => (
                      <TR key={priceRowKey(row)}>
                        <TD className="max-w-[14rem] truncate font-mono text-xs text-foreground" title={modelId(row)}>
                          {modelId(row)}
                        </TD>
                        <TD
                          className="hidden max-w-[11rem] truncate text-xs text-muted-foreground sm:table-cell"
                          title={row.displayName || undefined}
                        >
                          {row.displayName || "—"}
                        </TD>
                        <TD className="whitespace-nowrap text-right font-mono text-xs tabular-nums">
                          {formatPrice(row.input)}
                        </TD>
                        <TD className="whitespace-nowrap text-right font-mono text-xs tabular-nums">
                          {formatPrice(row.cacheRead)}
                        </TD>
                        <TD className="hidden whitespace-nowrap text-right font-mono text-xs tabular-nums md:table-cell">
                          {formatPrice(row.cacheWrite)}
                        </TD>
                        <TD className="whitespace-nowrap text-right font-mono text-xs tabular-nums">
                          {formatPrice(row.output)}
                        </TD>
                        <TD className="hidden whitespace-nowrap text-right font-mono text-xs tabular-nums md:table-cell">
                          {formatPrice(row.reasoning)}
                        </TD>
                      </TR>
                    ))}
                  </TBody>
                </Table>
              </div>
            )}
            <TablePagination
              page={pricePages.page}
              pageSize={pricePageSize}
              total={filteredPrices.length}
              pageCount={pricePages.pageCount}
              onPageChange={setPricePage}
              onPageSizeChange={setPricePageSize}
              config={{ hideOnSinglePage: true }}
            />
          </>
        )}
      </PageSection>

      <PageSection
        title={t("llmgateway.agentsTitle", "Coding agents")}
        description={t(
          "llmgateway.agentsDesc",
          "Point a coding agent at these endpoints. Prefix a model with slug/model to route to a specific provider.",
        )}
      >
        <PageCard>
          <dl className="grid gap-2.5 text-xs sm:grid-cols-[9rem_1fr]">
            <dt className="text-muted-foreground">{t("llmgateway.agentsBaseUrl", "Base URL")}</dt>
            <dd className="min-w-0">
              <code className="block truncate rounded-md border border-border bg-well px-2 py-1 font-mono text-foreground">
                {`${window.location.origin}/v1`}
              </code>
            </dd>
            <dt className="text-muted-foreground">{t("llmgateway.agentsKey", "API key")}</dt>
            <dd className="text-foreground">
              {t(
                "llmgateway.agentsKeyValue",
                "A workspace token or virtual key (sk-octarq-…). Mint one on the tokens or spend page.",
              )}
            </dd>
            <dt className="text-muted-foreground">{t("llmgateway.agentsModels", "Model list")}</dt>
            <dd className="min-w-0">
              <code className="block truncate rounded-md border border-border bg-well px-2 py-1 font-mono text-foreground">
                GET /v1/models
              </code>
            </dd>
            <dt className="text-muted-foreground">{t("llmgateway.agentsChat", "Chat format")}</dt>
            <dd className="min-w-0">
              <code className="block truncate rounded-md border border-border bg-well px-2 py-1 font-mono text-foreground">
                POST /v1/chat/completions
              </code>
            </dd>
            <dt className="text-muted-foreground">{t("llmgateway.agentsResponses", "Responses format")}</dt>
            <dd className="min-w-0">
              <code className="block truncate rounded-md border border-border bg-well px-2 py-1 font-mono text-foreground">
                POST /v1/responses
              </code>
            </dd>
            <dt className="text-muted-foreground">{t("llmgateway.agentsMessages", "Anthropic format")}</dt>
            <dd className="min-w-0">
              <code className="block truncate rounded-md border border-border bg-well px-2 py-1 font-mono text-foreground">
                POST /v1/messages
              </code>
            </dd>
            <dt className="text-muted-foreground">{t("llmgateway.agentsGeminiModels", "Gemini model list")}</dt>
            <dd className="min-w-0">
              <code className="block truncate rounded-md border border-border bg-well px-2 py-1 font-mono text-foreground">
                GET /v1beta/models
              </code>
            </dd>
            <dt className="text-muted-foreground">{t("llmgateway.agentsGemini", "Gemini format")}</dt>
            <dd className="min-w-0">
              <code className="block truncate rounded-md border border-border bg-well px-2 py-1 font-mono text-foreground">
                POST /v1beta/models/&#123;model&#125;:generateContent
              </code>
            </dd>
          </dl>
        </PageCard>
      </PageSection>

      {draft && (
        <Modal
          title={
            draft.id
              ? t("llmgateway.editProvider", "Edit provider")
              : t("llmgateway.addProvider", "Add provider")
          }
          onClose={() => setDraft(null)}
        >
          <Field
            label={t("llmgateway.fieldName", "Name")}
            hint={t("llmgateway.fieldNameHint", "A label your team recognizes. For example: Production Claude.")}
          >
            <Input value={draft.name} onChange={(e) => setDraft({ ...draft, name: e.target.value })} />
          </Field>
          <Field
            label={t("llmgateway.fieldSlug", "Routing slug")}
            hint={t(
              "llmgateway.fieldSlugHint",
              "Optional prefix for provider/model routing (for example: deepseek/deepseek-chat).",
            )}
          >
            <Input
              value={draft.slug ?? ""}
              onChange={(e) => setDraft({ ...draft, slug: e.target.value })}
              placeholder="openai"
            />
          </Field>
          <Field label={t("llmgateway.fieldBackend", "Backend preset")}>
            <Select
              aria-label={t("llmgateway.fieldBackend", "Backend preset")}
              value={draft.backend}
              onValueChange={applyBackendPreset}
              options={backendOptions}
              placeholder={t("llmgateway.fieldBackendPlaceholder", "Choose a backend preset")}
            />
          </Field>
          <Field
            label={t("llmgateway.fieldApiKey", "API key")}
            hint={draft.id ? t("llmgateway.fieldApiKeyKeep", "Leave empty to keep the stored key.") : undefined}
          >
            <Input
              type="password"
              autoComplete="off"
              value={draft.apiKey ?? ""}
              onChange={(e) => setDraft({ ...draft, apiKey: e.target.value })}
            />
          </Field>
          <Field
            label={t("llmgateway.fieldChatUrl", "Chat URL")}
            hint={t("llmgateway.fieldChatUrlHint", "OpenAI-compatible /v1 endpoint for chat completions.")}
          >
            <Input
              value={draft.chatUrl ?? ""}
              onChange={(e) => setDraft({ ...draft, chatUrl: e.target.value })}
              placeholder="https://api.openai.com/v1"
            />
          </Field>
          <Field
            label={t("llmgateway.fieldResponsesUrl", "Responses URL")}
            hint={t("llmgateway.fieldResponsesUrlHint", "OpenAI Responses API endpoint for Codex.")}
          >
            <Input
              value={draft.responsesUrl ?? ""}
              onChange={(e) => setDraft({ ...draft, responsesUrl: e.target.value })}
              placeholder="https://api.openai.com/v1"
            />
          </Field>
          <Field
            label={t("llmgateway.fieldAnthropicUrl", "Anthropic URL")}
            hint={t("llmgateway.fieldAnthropicUrlHint", "Native Anthropic Messages endpoint for Claude Code.")}
          >
            <Input
              value={draft.anthropicUrl ?? ""}
              onChange={(e) => setDraft({ ...draft, anthropicUrl: e.target.value })}
              placeholder="https://api.anthropic.com"
            />
          </Field>
          <Field
            label={t("llmgateway.fieldGeminiUrl", "Gemini URL")}
            hint={t("llmgateway.fieldGeminiUrlHint", "Native Gemini v1beta endpoint for Gemini CLI.")}
          >
            <Input
              value={draft.geminiUrl ?? ""}
              onChange={(e) => setDraft({ ...draft, geminiUrl: e.target.value })}
              placeholder="https://generativelanguage.googleapis.com/v1beta"
            />
          </Field>
          <Field
            label={t("llmgateway.fieldHeadersJson", "Custom headers (JSON)")}
            hint={t("llmgateway.fieldHeadersJsonHint", "Optional JSON object of extra upstream HTTP headers.")}
          >
            <Textarea
              rows={2}
              value={draft.headersJson ?? ""}
              onChange={(e) => setDraft({ ...draft, headersJson: e.target.value })}
              placeholder='{"HTTP-Referer":"https://example.com"}'
            />
          </Field>
          <div className="mb-3 flex items-center justify-between gap-3">
            <p className="text-xs text-muted-foreground">
              {t("llmgateway.modelsHint", "Load the models from the provider. Do not type a model name.")}
            </p>
            <Button
              size="sm"
              variant="outline"
              className="shrink-0 whitespace-nowrap"
              disabled={modelsBusy || !draft.backend}
              onClick={() => void loadModels(draft)}
            >
              {modelsBusy
                ? t("llmgateway.modelsLoading", "Loading…")
                : t("llmgateway.modelsLoad", "Load models")}
            </Button>
          </div>
          {modelsFailed && (
            <p
              role="alert"
              className="mb-3 rounded-xl border border-danger-border bg-danger-bg p-3 text-xs text-danger-fg"
            >
              {t(
                "llmgateway.modelsFailed",
                "The provider did not list its models. Check the preset, endpoint URLs, and API key.",
              )}
            </p>
          )}
          <Field label={t("llmgateway.fieldModel", "Model")}>
            <Select
              aria-label={t("llmgateway.fieldModel", "Model")}
              value={draft.model ?? ""}
              onValueChange={(v) => setDraft({ ...draft, model: v })}
              options={modelOptions(draft.model)}
              disabled={models.length === 0}
              placeholder={t("llmgateway.modelsPlaceholder", "Load the models first")}
            />
          </Field>
          <Field
            label={t("llmgateway.fieldCheapModel", "Cheap model")}
            hint={t("llmgateway.fieldCheapModelHint", "Used for short jobs. Leave empty to use the main model.")}
          >
            <Select
              aria-label={t("llmgateway.fieldCheapModel", "Cheap model")}
              value={draft.cheapModel ?? ""}
              onValueChange={(v) => setDraft({ ...draft, cheapModel: v })}
              options={[
                { value: "", label: t("llmgateway.cheapModelSame", "Same as the main model") },
                ...modelOptions(draft.cheapModel),
              ]}
              disabled={models.length === 0}
              placeholder={t("llmgateway.cheapModelSame", "Same as the main model")}
            />
          </Field>
          <div className="mt-4 flex justify-end gap-2">
            <Button variant="ghost" onClick={() => setDraft(null)}>
              {t("llmgateway.cancel", "Cancel")}
            </Button>
            <Button disabled={busy || !draft.name.trim() || !draft.backend} onClick={() => void save()}>
              {t("llmgateway.save", "Save")}
            </Button>
          </div>
        </Modal>
      )}
    </PageShell>
  );
}

export default GatewaySettings;
