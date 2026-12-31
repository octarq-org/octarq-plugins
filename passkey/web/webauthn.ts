export function isPasskeySupported(): boolean {
  return (
    typeof window !== "undefined" &&
    typeof window.PublicKeyCredential !== "undefined" &&
    typeof navigator !== "undefined" &&
    Boolean(navigator.credentials)
  );
}

export function base64UrlToBuffer(value: string): ArrayBuffer {
  const padded = value.replace(/-/g, "+").replace(/_/g, "/");
  const padLen = (4 - (padded.length % 4)) % 4;
  const binary = atob(padded + "=".repeat(padLen));
  const bytes = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i++) {
    bytes[i] = binary.charCodeAt(i);
  }
  return bytes.buffer;
}

export function bufferToBase64Url(input: ArrayBuffer | ArrayBufferView): string {
  const bytes =
    input instanceof ArrayBuffer
      ? new Uint8Array(input)
      : new Uint8Array(input.buffer, input.byteOffset, input.byteLength);
  let binary = "";
  for (let i = 0; i < bytes.length; i++) {
    binary += String.fromCharCode(bytes[i]);
  }
  return btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

interface RawDescriptor {
  id: string;
  type: PublicKeyCredentialType;
  transports?: AuthenticatorTransport[];
}

export interface RawCreationPublicKey {
  challenge: string;
  rp: PublicKeyCredentialRpEntity;
  user: {
    id: string;
    name: string;
    displayName: string;
  };
  pubKeyCredParams: PublicKeyCredentialParameters[];
  timeout?: number;
  excludeCredentials?: RawDescriptor[];
  authenticatorSelection?: AuthenticatorSelectionCriteria;
  attestation?: AttestationConveyancePreference;
}

export interface RawRequestPublicKey {
  challenge: string;
  timeout?: number;
  rpId?: string;
  allowCredentials?: RawDescriptor[];
  userVerification?: UserVerificationRequirement;
}

export function prepareCreationOptions(raw: RawCreationPublicKey): PublicKeyCredentialCreationOptions {
  return {
    ...raw,
    challenge: base64UrlToBuffer(raw.challenge),
    user: {
      ...raw.user,
      id: base64UrlToBuffer(raw.user.id),
    },
    excludeCredentials: raw.excludeCredentials?.map((item) => ({
      ...item,
      id: base64UrlToBuffer(item.id),
    })),
  };
}

export function prepareRequestOptions(raw: RawRequestPublicKey): PublicKeyCredentialRequestOptions {
  return {
    ...raw,
    challenge: base64UrlToBuffer(raw.challenge),
    allowCredentials: raw.allowCredentials?.map((item) => ({
      ...item,
      id: base64UrlToBuffer(item.id),
    })),
  };
}

export function serializeCreationCredential(cred: PublicKeyCredential): Record<string, unknown> {
  const response = cred.response as AuthenticatorAttestationResponse & {
    getTransports?: () => AuthenticatorTransport[];
  };
  const transports = typeof response.getTransports === "function" ? response.getTransports() : undefined;
  return {
    id: cred.id,
    rawId: bufferToBase64Url(cred.rawId),
    type: cred.type,
    response: {
      attestationObject: bufferToBase64Url(response.attestationObject),
      clientDataJSON: bufferToBase64Url(response.clientDataJSON),
      ...(transports && transports.length > 0 ? { transports } : {}),
    },
  };
}

export function serializeAssertionCredential(cred: PublicKeyCredential): Record<string, unknown> {
  const response = cred.response as AuthenticatorAssertionResponse;
  return {
    id: cred.id,
    rawId: bufferToBase64Url(cred.rawId),
    type: cred.type,
    response: {
      authenticatorData: bufferToBase64Url(response.authenticatorData),
      clientDataJSON: bufferToBase64Url(response.clientDataJSON),
      signature: bufferToBase64Url(response.signature),
      ...(response.userHandle ? { userHandle: bufferToBase64Url(response.userHandle) } : {}),
    },
  };
}
