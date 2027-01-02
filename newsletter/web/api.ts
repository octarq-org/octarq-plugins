import { ApiError } from "@octarq/plugin-sdk";
import type {
  CreateIssueInput,
  CreateListInput,
  DeleteResult,
  ImportSubscribersInput,
  ImportSubscribersResult,
  IssueDTO,
  ListDeliveriesParams,
  ListDeliveriesResponse,
  ListIssuesParams,
  ListIssuesResponse,
  ListListsResponse,
  ListSubscribersParams,
  ListSubscribersResponse,
  NewsletterListDTO,
  TestSendIssueInput,
  TestSendIssueResult,
  UpdateIssueInput,
  UpdateListInput,
} from "./types";

const BASE = "/api/newsletter";

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = {};
  if (body !== undefined) {
    headers["Content-Type"] = "application/json";
  }

  const res = await fetch(`${BASE}${path}`, {
    method,
    credentials: "same-origin",
    headers,
    body: body !== undefined ? JSON.stringify(body) : undefined,
  });

  const requestId = res.headers.get("X-Request-Id") ?? res.headers.get("x-request-id") ?? undefined;
  const contentType = res.headers.get("content-type") ?? "";
  let parsed: unknown = undefined;

  if (contentType.includes("application/json")) {
    try {
      parsed = await res.json();
    } catch {
      parsed = undefined;
    }
  } else {
    const text = await res.text();
    if (text) {
      try {
        parsed = JSON.parse(text);
      } catch {
        parsed = text;
      }
    }
  }

  if (!res.ok) {
    let message = `HTTP ${res.status}`;
    if (parsed && typeof parsed === "object") {
      const record = parsed as Record<string, unknown>;
      if (typeof record.error === "string" && record.error.trim()) {
        message = record.error;
      } else if (typeof record.message === "string" && record.message.trim()) {
        message = record.message;
      }
    } else if (typeof parsed === "string" && parsed.trim()) {
      message = parsed.trim();
    }
    throw new ApiError(res.status, message, parsed, requestId);
  }

  return parsed as T;
}

function buildQuery(params: Record<string, string | number | undefined>): string {
  const sp = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value !== undefined && value !== "") {
      sp.set(key, String(value));
    }
  }
  const qs = sp.toString();
  return qs ? `?${qs}` : "";
}

export const newsletterApi = {
  listLists(): Promise<ListListsResponse> {
    return request<ListListsResponse>("GET", "/lists");
  },

  createList(input: CreateListInput): Promise<NewsletterListDTO> {
    return request<NewsletterListDTO>("POST", "/lists", input);
  },

  updateList(id: number, input: UpdateListInput): Promise<NewsletterListDTO> {
    return request<NewsletterListDTO>("PUT", `/lists/${id}`, input);
  },

  deleteList(id: number): Promise<DeleteResult> {
    return request<DeleteResult>("DELETE", `/lists/${id}`);
  },

  listSubscribers(listId: number, params: ListSubscribersParams = {}): Promise<ListSubscribersResponse> {
    const qs = buildQuery({
      status: params.status,
      q: params.q,
      limit: params.limit,
      offset: params.offset,
    });
    return request<ListSubscribersResponse>("GET", `/lists/${listId}/subscribers${qs}`);
  },

  importSubscribers(listId: number, input: ImportSubscribersInput): Promise<ImportSubscribersResult> {
    return request<ImportSubscribersResult>("POST", `/lists/${listId}/subscribers/import`, input);
  },

  deleteSubscriber(listId: number, subId: number): Promise<DeleteResult> {
    return request<DeleteResult>("DELETE", `/lists/${listId}/subscribers/${subId}`);
  },

  listIssues(listId: number, params: ListIssuesParams = {}): Promise<ListIssuesResponse> {
    const qs = buildQuery({
      limit: params.limit,
      offset: params.offset,
    });
    return request<ListIssuesResponse>("GET", `/lists/${listId}/issues${qs}`);
  },

  createIssue(listId: number, input: CreateIssueInput): Promise<IssueDTO> {
    return request<IssueDTO>("POST", `/lists/${listId}/issues`, input);
  },

  updateIssue(issueId: number, input: UpdateIssueInput): Promise<IssueDTO> {
    return request<IssueDTO>("PUT", `/issues/${issueId}`, input);
  },

  deleteIssue(issueId: number): Promise<DeleteResult> {
    return request<DeleteResult>("DELETE", `/issues/${issueId}`);
  },

  testSendIssue(issueId: number, input: TestSendIssueInput): Promise<TestSendIssueResult> {
    return request<TestSendIssueResult>("POST", `/issues/${issueId}/test`, input);
  },

  sendIssue(issueId: number): Promise<IssueDTO> {
    return request<IssueDTO>("POST", `/issues/${issueId}/send`);
  },

  listDeliveries(issueId: number, params: ListDeliveriesParams = {}): Promise<ListDeliveriesResponse> {
    const qs = buildQuery({
      limit: params.limit,
      offset: params.offset,
    });
    return request<ListDeliveriesResponse>("GET", `/issues/${issueId}/deliveries${qs}`);
  },
};
