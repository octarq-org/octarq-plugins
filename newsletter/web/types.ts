export type ListStatus = "active" | "inactive";

export type SubscriberStatus = "pending" | "subscribed" | "unsubscribed" | "bounced";

export type IssueStatus = "draft" | "sending" | "sent" | "failed";

export type DeliveryStatus = "pending" | "sent" | "failed" | "skipped";

export interface NewsletterListDTO {
  id: number;
  listKey: string;
  name: string;
  description: string;
  fromName: string;
  replyTo: string;
  allowedOrigins: string[];
  doubleOptIn: boolean;
  status: ListStatus;
  subscriberCount: number;
  createdAt: string;
  updatedAt: string;
}

export interface SubscriberDTO {
  id: number;
  listId: number;
  email: string;
  status: SubscriberStatus;
  source: string;
  referer: string;
  subscribedAt?: string;
  unsubscribedAt?: string;
  createdAt: string;
  updatedAt: string;
}

export interface IssueDTO {
  id: number;
  listId: number;
  subject: string;
  bodyMarkdown: string;
  bodyHtml: string;
  status: IssueStatus;
  totalCount: number;
  sentCount: number;
  failedCount: number;
  sentAt?: string;
  createdAt: string;
  updatedAt: string;
}

export interface DeliveryDTO {
  id: number;
  issueId: number;
  subscriberId: number;
  email: string;
  status: DeliveryStatus;
  error: string;
  sentAt?: string;
  createdAt: string;
}

export interface ListListsResponse {
  lists: NewsletterListDTO[];
  total: number;
}

export interface CreateListInput {
  listKey: string;
  name: string;
  description?: string;
  fromName?: string;
  replyTo?: string;
  allowedOrigins?: string[];
  doubleOptIn?: boolean;
  status?: ListStatus;
}

export interface UpdateListInput {
  name: string;
  description?: string;
  fromName?: string;
  replyTo?: string;
  allowedOrigins?: string[];
  doubleOptIn?: boolean;
  status: ListStatus;
}

export interface ListSubscribersParams {
  status?: SubscriberStatus | "";
  q?: string;
  limit?: number;
  offset?: number;
}

export interface ListSubscribersResponse {
  subscribers: SubscriberDTO[];
  total: number;
}

export interface ImportSubscribersInput {
  emails: string[];
  source?: string;
  dryRun?: boolean;
}

export interface ImportSubscribersResult {
  inserted: number;
  skipped: number;
  invalid: number;
}

export interface ListIssuesParams {
  limit?: number;
  offset?: number;
}

export interface ListIssuesResponse {
  issues: IssueDTO[];
  total: number;
}

export interface CreateIssueInput {
  subject: string;
  bodyMarkdown: string;
}

export interface UpdateIssueInput {
  subject: string;
  bodyMarkdown: string;
}

export interface TestSendIssueInput {
  email: string;
}

export interface TestSendIssueResult {
  sent: boolean;
}

export interface ListDeliveriesParams {
  limit?: number;
  offset?: number;
}

export interface ListDeliveriesResponse {
  deliveries: DeliveryDTO[];
  total: number;
}

export interface DeleteResult {
  deleted: boolean;
}
