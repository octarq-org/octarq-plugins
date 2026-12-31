import { req } from "@octarq/plugin-sdk";

export interface LLMProviderDTO {
  id: number;
  slug: string;
  name: string;
  backend: string;
  chatUrl: string;
  responsesUrl: string;
  anthropicUrl: string;
  geminiUrl: string;
  headersJson: string;
  model: string;
  cheapModel: string;
  isDefault: boolean;
  hasKey: boolean;
  createdAt: string;
  updatedAt: string;
}

export interface LLMProviderInput {
  slug?: string;
  name: string;
  backend: string;
  apiKey?: string;
  chatUrl?: string;
  responsesUrl?: string;
  anthropicUrl?: string;
  geminiUrl?: string;
  headersJson?: string;
  model?: string;
  cheapModel?: string;
}

export interface BackendPresetDTO {
  id: string;
  name: string;
  chatUrl?: string;
  responsesUrl?: string;
  anthropicUrl?: string;
  geminiUrl?: string;
}

export interface ModelPriceDTO {
  model: string;
  displayName: string;
  providerId: string;
  input: number;
  output: number;
  reasoning: number;
  cacheRead: number;
  cacheWrite: number;
}

export interface DiscoveredModelDTO {
  id: string;
  object?: string;
  owned_by?: string;
}

export interface DiscoverModelsInput {
  providerId?: number;
  backend?: string;
  chatUrl?: string;
  anthropicUrl?: string;
  apiKey?: string;
}

const API_BASE = "/api/llm-gateway";

export const gatewayApi = {
  async listProviders(): Promise<LLMProviderDTO[]> {
    const res = await req<{ providers: LLMProviderDTO[] }>("GET", `${API_BASE}/providers`);
    return res.providers ?? [];
  },

  async createProvider(body: LLMProviderInput): Promise<LLMProviderDTO> {
    const res = await req<{ provider: LLMProviderDTO }>("POST", `${API_BASE}/providers`, body);
    return res.provider;
  },

  async updateProvider(id: number, body: LLMProviderInput): Promise<LLMProviderDTO> {
    const res = await req<{ provider: LLMProviderDTO }>("PUT", `${API_BASE}/providers/${id}`, body);
    return res.provider;
  },

  async deleteProvider(id: number): Promise<void> {
    await req<{ ok: boolean }>("DELETE", `${API_BASE}/providers/${id}`);
  },

  async setDefaultProvider(id: number): Promise<void> {
    await req<{ ok: boolean }>("POST", `${API_BASE}/providers/${id}/default`);
  },

  async testProvider(id: number): Promise<{ ok: boolean; model: string }> {
    return req<{ ok: boolean; model: string }>("POST", `${API_BASE}/providers/${id}/test`);
  },

  async discoverModels(body: DiscoverModelsInput): Promise<DiscoveredModelDTO[]> {
    const res = await req<{ models: DiscoveredModelDTO[] }>("POST", `${API_BASE}/models`, body);
    return res.models ?? [];
  },

  async listBackends(): Promise<{ backends: string[]; presets: BackendPresetDTO[] }> {
    const res = await req<{ backends: string[]; presets?: BackendPresetDTO[] }>("GET", `${API_BASE}/backends`);
    return {
      backends: res.backends ?? [],
      presets: res.presets ?? [],
    };
  },

  async listPrices(): Promise<ModelPriceDTO[]> {
    const res = await req<{ prices: ModelPriceDTO[] }>("GET", `${API_BASE}/prices`);
    return res.prices ?? [];
  },
};
