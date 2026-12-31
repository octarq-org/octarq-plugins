import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { ConfirmProvider, I18nProvider, ToastProvider, req } from "@octarq/plugin-sdk";
import LoginPasskeyButton from "./LoginPasskeyButton";
import PasskeysPage from "./Page";
import {
  base64UrlToBuffer,
  bufferToBase64Url,
  prepareCreationOptions,
  prepareRequestOptions,
  serializeAssertionCredential,
  serializeCreationCredential,
} from "./webauthn";

vi.mock("@octarq/plugin-sdk", async () => {
  const actual = await vi.importActual<typeof import("@octarq/plugin-sdk")>("@octarq/plugin-sdk");
  return {
    ...actual,
    req: vi.fn(),
  };
});

function bytesOf(arr: number[]): ArrayBuffer {
  return new Uint8Array(arr).buffer;
}

const originalPublicKeyCredential = (window as unknown as { PublicKeyCredential?: unknown }).PublicKeyCredential;
const originalCredentials = navigator.credentials;

beforeEach(() => {
  cleanup();
  vi.clearAllMocks();
  (window as unknown as { PublicKeyCredential?: unknown }).PublicKeyCredential = function PublicKeyCredential() {};
});

afterEach(() => {
  (window as unknown as { PublicKeyCredential?: unknown }).PublicKeyCredential = originalPublicKeyCredential;
  Object.defineProperty(navigator, "credentials", {
    configurable: true,
    value: originalCredentials,
  });
  vi.unstubAllGlobals();
});

describe("webauthn helpers", () => {
  it("round-trips base64url buffers without padding", () => {
    const raw = new Uint8Array([0, 1, 2, 251, 252, 253, 254, 255]);
    const encoded = bufferToBase64Url(raw);
    expect(encoded).not.toContain("+");
    expect(encoded).not.toContain("/");
    expect(encoded).not.toContain("=");
    const decoded = new Uint8Array(base64UrlToBuffer(encoded));
    expect(Array.from(decoded)).toEqual(Array.from(raw));
  });

  it("prepares creation and request options and serializes credentials", () => {
    const createOpts = prepareCreationOptions({
      challenge: bufferToBase64Url(new Uint8Array([1, 2, 3, 4])),
      rp: { id: "app.example.com", name: "Octarq" },
      user: {
        id: bufferToBase64Url(new Uint8Array([0, 0, 0, 0, 0, 0, 0, 1])),
        name: "alice@example.com",
        displayName: "alice@example.com",
      },
      pubKeyCredParams: [{ type: "public-key", alg: -7 }],
      excludeCredentials: [{ id: bufferToBase64Url(new Uint8Array([9, 8, 7])), type: "public-key" }],
    });
    expect(new Uint8Array(createOpts.challenge as ArrayBuffer)).toEqual(new Uint8Array([1, 2, 3, 4]));
    expect(new Uint8Array(createOpts.user.id as ArrayBuffer)).toEqual(new Uint8Array([0, 0, 0, 0, 0, 0, 0, 1]));
    expect(new Uint8Array(createOpts.excludeCredentials![0].id as ArrayBuffer)).toEqual(new Uint8Array([9, 8, 7]));

    const reqOpts = prepareRequestOptions({
      challenge: bufferToBase64Url(new Uint8Array([5, 6, 7])),
      allowCredentials: [{ id: bufferToBase64Url(new Uint8Array([4, 3])), type: "public-key" }],
    });
    expect(new Uint8Array(reqOpts.challenge as ArrayBuffer)).toEqual(new Uint8Array([5, 6, 7]));
    expect(new Uint8Array(reqOpts.allowCredentials![0].id as ArrayBuffer)).toEqual(new Uint8Array([4, 3]));

    const created = serializeCreationCredential({
      id: "cred-1",
      rawId: bytesOf([10, 11]),
      type: "public-key",
      response: {
        attestationObject: bytesOf([12, 13]),
        clientDataJSON: bytesOf([14, 15]),
        getTransports: () => ["internal"],
      },
    } as unknown as PublicKeyCredential);
    expect(created.id).toBe("cred-1");
    expect((created.response as Record<string, unknown>).transports).toEqual(["internal"]);

    const asserted = serializeAssertionCredential({
      id: "cred-1",
      rawId: bytesOf([10, 11]),
      type: "public-key",
      response: {
        authenticatorData: bytesOf([20, 21]),
        clientDataJSON: bytesOf([22, 23]),
        signature: bytesOf([24, 25]),
        userHandle: bytesOf([0, 0, 0, 0, 0, 0, 0, 1]),
      },
    } as unknown as PublicKeyCredential);
    expect(asserted.id).toBe("cred-1");
    expect((asserted.response as Record<string, unknown>).userHandle).toBe(
      bufferToBase64Url(new Uint8Array([0, 0, 0, 0, 0, 0, 0, 1])),
    );
  });
});

describe("LoginPasskeyButton", () => {
  it("hides when browser lacks PublicKeyCredential", () => {
    delete (window as unknown as { PublicKeyCredential?: unknown }).PublicKeyCredential;
    const { container } = render(
      <I18nProvider>
        <LoginPasskeyButton />
      </I18nProvider>,
    );
    expect(container.firstChild).toBeNull();
  });

  it("navigates to /admin/ on successful sign-in", async () => {
    const onNavigate = vi.fn();
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce({
        ok: true,
        json: async () => ({ publicKey: { challenge: bufferToBase64Url(new Uint8Array([1, 2, 3])) } }),
      })
      .mockResolvedValueOnce({
        ok: true,
        json: async () => ({ ok: true, twoFactorRequired: false }),
      });
    vi.stubGlobal("fetch", fetchMock);
    Object.defineProperty(navigator, "credentials", {
      configurable: true,
      value: {
        get: vi.fn().mockResolvedValue({
          id: "cred-1",
          rawId: bytesOf([1, 2]),
          type: "public-key",
          response: {
            authenticatorData: bytesOf([3, 4]),
            clientDataJSON: bytesOf([5, 6]),
            signature: bytesOf([7, 8]),
            userHandle: bytesOf([0, 0, 0, 0, 0, 0, 0, 1]),
          },
        }),
      },
    });

    render(
      <I18nProvider>
        <LoginPasskeyButton onNavigate={onNavigate} />
      </I18nProvider>,
    );

    fireEvent.click(screen.getByRole("button", { name: /sign in with passkey/i }));
    await waitFor(() => {
      expect(onNavigate).toHaveBeenCalledWith("/admin/");
    });
    expect(fetchMock).toHaveBeenNthCalledWith(
      1,
      "/api/auth/passkey/login/begin",
      expect.objectContaining({ method: "POST", credentials: "include" }),
    );
    expect(fetchMock).toHaveBeenNthCalledWith(
      2,
      "/api/auth/passkey/login/finish",
      expect.objectContaining({ method: "POST", credentials: "include" }),
    );
  });

  it("navigates to /admin/?twofa=1 when twoFactorRequired is true", async () => {
    const onNavigate = vi.fn();
    vi.stubGlobal(
      "fetch",
      vi
        .fn()
        .mockResolvedValueOnce({
          ok: true,
          json: async () => ({ publicKey: { challenge: bufferToBase64Url(new Uint8Array([1, 2, 3])) } }),
        })
        .mockResolvedValueOnce({
          ok: true,
          json: async () => ({ ok: true, twoFactorRequired: true }),
        }),
    );
    Object.defineProperty(navigator, "credentials", {
      configurable: true,
      value: {
        get: vi.fn().mockResolvedValue({
          id: "cred-1",
          rawId: bytesOf([1, 2]),
          type: "public-key",
          response: {
            authenticatorData: bytesOf([3, 4]),
            clientDataJSON: bytesOf([5, 6]),
            signature: bytesOf([7, 8]),
            userHandle: bytesOf([0, 0, 0, 0, 0, 0, 0, 1]),
          },
        }),
      },
    });

    render(
      <I18nProvider>
        <LoginPasskeyButton onNavigate={onNavigate} />
      </I18nProvider>,
    );

    fireEvent.click(screen.getByRole("button", { name: /sign in with passkey/i }));
    await waitFor(() => {
      expect(onNavigate).toHaveBeenCalledWith("/admin/?twofa=1");
    });
  });

  it("shows a single generic error line on failure", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValueOnce({
        ok: false,
        status: 401,
      }),
    );
    Object.defineProperty(navigator, "credentials", {
      configurable: true,
      value: { get: vi.fn() },
    });

    render(
      <I18nProvider>
        <LoginPasskeyButton />
      </I18nProvider>,
    );

    fireEvent.click(screen.getByRole("button", { name: /sign in with passkey/i }));
    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toMatch(/passkey sign-in failed/i);
  });
});

describe("PasskeysPage", () => {
  function renderPage() {
    return render(
      <I18nProvider>
        <ToastProvider>
          <ConfirmProvider>
            <PasskeysPage />
          </ConfirmProvider>
        </ToastProvider>
      </I18nProvider>,
    );
  }

  it("lists credentials, adds a passkey, and deletes a passkey", async () => {
    const mockedReq = vi.mocked(req);
    mockedReq
      .mockResolvedValueOnce([
        {
          id: 1,
          name: "Work MacBook",
          createdAt: "2026-12-30T10:00:00Z",
          lastUsedAt: "2026-12-31T08:00:00Z",
        },
      ])
      .mockResolvedValueOnce([
        {
          id: 1,
          name: "Work MacBook",
          createdAt: "2026-12-30T10:00:00Z",
          lastUsedAt: "2026-12-31T08:00:00Z",
        },
        {
          id: 2,
          name: "YubiKey 5",
          createdAt: "2026-12-31T09:00:00Z",
          lastUsedAt: null,
        },
      ])
      .mockResolvedValueOnce(undefined)
      .mockResolvedValueOnce([
        {
          id: 2,
          name: "YubiKey 5",
          createdAt: "2026-12-31T09:00:00Z",
          lastUsedAt: null,
        },
      ]);

    vi.stubGlobal(
      "fetch",
      vi
        .fn()
        .mockResolvedValueOnce({
          ok: true,
          json: async () => ({
            publicKey: {
              challenge: bufferToBase64Url(new Uint8Array([1, 2, 3])),
              rp: { id: "app.example.com", name: "Octarq" },
              user: {
                id: bufferToBase64Url(new Uint8Array([0, 0, 0, 0, 0, 0, 0, 1])),
                name: "alice@example.com",
                displayName: "alice@example.com",
              },
              pubKeyCredParams: [{ type: "public-key", alg: -7 }],
            },
          }),
        })
        .mockResolvedValueOnce({
          ok: true,
          status: 201,
          json: async () => ({ id: 2, name: "YubiKey 5", createdAt: "2026-12-31T09:00:00Z" }),
        }),
    );

    Object.defineProperty(navigator, "credentials", {
      configurable: true,
      value: {
        create: vi.fn().mockResolvedValue({
          id: "cred-2",
          rawId: bytesOf([5, 6, 7]),
          type: "public-key",
          response: {
            attestationObject: bytesOf([8, 9]),
            clientDataJSON: bytesOf([10, 11]),
            getTransports: () => ["usb"],
          },
        }),
      },
    });

    renderPage();

    expect(await screen.findByText("Work MacBook")).toBeTruthy();

    const input = screen.getByPlaceholderText(/macbook touch id/i);
    fireEvent.change(input, { target: { value: "YubiKey 5" } });
    fireEvent.click(screen.getByRole("button", { name: /add passkey/i }));

    expect(await screen.findByText("YubiKey 5")).toBeTruthy();

    const deleteButtons = screen.getAllByRole("button", { name: /delete/i });
    fireEvent.click(deleteButtons[0]);

    const confirmBtn = await screen.findByRole("button", { name: /confirm|delete/i });
    fireEvent.click(confirmBtn);

    await waitFor(() => {
      expect(mockedReq).toHaveBeenCalledWith("DELETE", "/api/passkey/credentials/1");
    });
    await waitFor(() => {
      expect(screen.queryByText("Work MacBook")).toBeNull();
    });
  });
});
