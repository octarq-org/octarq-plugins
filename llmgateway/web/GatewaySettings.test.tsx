import { beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { ApiError, ConfirmProvider, I18nProvider, ToastProvider, req } from "@octarq/plugin-sdk";
import GatewaySettings from "./GatewaySettings";

vi.mock("@octarq/plugin-sdk", async () => {
  const actual = await vi.importActual<typeof import("@octarq/plugin-sdk")>("@octarq/plugin-sdk");
  return {
    ...actual,
    req: vi.fn(),
  };
});

function renderPage() {
  return render(
    <I18nProvider>
      <ToastProvider>
        <ConfirmProvider>
          <GatewaySettings />
        </ConfirmProvider>
      </ToastProvider>
    </I18nProvider>,
  );
}

const sampleProviders = [
  {
    id: 1,
    slug: "openai",
    name: "Production OpenAI",
    backend: "openai",
    chatUrl: "https://api.openai.com/v1",
    responsesUrl: "https://api.openai.com/v1",
    anthropicUrl: "",
    geminiUrl: "",
    headersJson: "",
    model: "gpt-4o",
    cheapModel: "gpt-4o-mini",
    isDefault: true,
    hasKey: true,
    createdAt: "2026-12-31T00:00:00Z",
    updatedAt: "2026-12-31T00:00:00Z",
  },
];

const samplePrices = [
  {
    model: "gpt-4o",
    displayName: "GPT-4o",
    providerId: "openai",
    input: 2.5,
    output: 10,
    reasoning: 0,
    cacheRead: 1.25,
    cacheWrite: 0,
  },
  {
    model: "claude-sonnet-4-6",
    displayName: "Claude Sonnet 4.6",
    providerId: "anthropic",
    input: 3,
    output: 15,
    reasoning: 0,
    cacheRead: 0.3,
    cacheWrite: 3.75,
  },
];

const sampleBackends = {
  backends: ["openai", "anthropic", "deepseek", "custom"],
  presets: [
    {
      id: "openai",
      name: "OpenAI",
      chatUrl: "https://api.openai.com/v1",
      responsesUrl: "https://api.openai.com/v1",
    },
    {
      id: "anthropic",
      name: "Anthropic",
      anthropicUrl: "https://api.anthropic.com",
    },
    {
      id: "deepseek",
      name: "DeepSeek",
      chatUrl: "https://api.deepseek.com/v1",
      anthropicUrl: "https://api.deepseek.com/anthropic",
    },
    {
      id: "custom",
      name: "Custom",
    },
  ],
};

beforeEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe("GatewaySettings", () => {
  it("recovers cleanly when retry succeeds after initial 500", async () => {
    const mockedReq = vi.mocked(req);
    mockedReq.mockRejectedValueOnce(new ApiError(500, "server error"));
    mockedReq.mockRejectedValueOnce(new ApiError(500, "server error"));
    mockedReq.mockRejectedValueOnce(new ApiError(500, "server error"));

    mockedReq.mockResolvedValueOnce({ providers: sampleProviders });
    mockedReq.mockResolvedValueOnce({ prices: samplePrices });
    mockedReq.mockResolvedValueOnce(sampleBackends);

    renderPage();

    const retry = await screen.findByRole("button", { name: /retry|try again/i });
    fireEvent.click(retry);

    await waitFor(() => {
      expect(screen.getByText("Production OpenAI")).toBeTruthy();
    });
    expect(screen.getByText("openai/gpt-4o")).toBeTruthy();
  });

  it("renders providers, filters prices, and opens add provider modal", async () => {
    const mockedReq = vi.mocked(req);
    mockedReq.mockResolvedValueOnce({ providers: sampleProviders });
    mockedReq.mockResolvedValueOnce({ prices: samplePrices });
    mockedReq.mockResolvedValueOnce(sampleBackends);

    renderPage();

    await waitFor(() => {
      expect(screen.getByText("Production OpenAI")).toBeTruthy();
    });

    const search = screen.getByLabelText("Search models");
    fireEvent.change(search, { target: { value: "claude" } });
    expect(screen.getByText("anthropic/claude-sonnet-4-6")).toBeTruthy();
    expect(screen.queryByText("openai/gpt-4o")).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Add provider" }));
    expect(screen.getByText("Routing slug")).toBeTruthy();
    expect(screen.getByText("Chat URL")).toBeTruthy();
    expect(screen.getByText("Anthropic URL")).toBeTruthy();
    expect(screen.getByText("Gemini URL")).toBeTruthy();
  });
});
