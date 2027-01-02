import { useCallback, useEffect, useMemo, useState, type FormEvent, type ReactNode } from "react";
import {
  Alert,
  ApiError,
  Button,
  Field,
  FormDialog,
  FormError,
  Input,
  LoadFailure,
  Modal,
  PageCard,
  PageEmpty,
  PageSection,
  PageShell,
  Select,
  StatCard,
  StatusBadge,
  Switch,
  TBody,
  TD,
  TH,
  THead,
  TR,
  TabBar,
  Table,
  TableSkeleton,
  Textarea,
  confirmDialog,
  toast,
  useTranslation,
  type StatusTone,
} from "@octarq/plugin-sdk";
import {
  Eye,
  FlaskConical,
  List as ListIcon,
  Mail,
  Pencil,
  Plus,
  RefreshCw,
  Send,
  Trash2,
  Upload,
  Users,
} from "lucide-react";
import { newsletterApi } from "../api";
import type {
  DeliveryDTO,
  DeliveryStatus,
  ImportSubscribersResult,
  IssueDTO,
  IssueStatus,
  ListStatus,
  NewsletterListDTO,
  SubscriberDTO,
  SubscriberStatus,
} from "../types";

type ActiveTab = "lists" | "subscribers" | "issues";

const LIST_KEY_PATTERN = /^[a-z0-9][a-z0-9_-]{0,63}$/;
const PAGE_SIZE = 50;
const MAX_IMPORT_EMAILS = 1000;

interface ListFormState {
  listKey: string;
  name: string;
  description: string;
  fromName: string;
  replyTo: string;
  allowedOriginsText: string;
  doubleOptIn: boolean;
  status: ListStatus;
}

const EMPTY_LIST_FORM: ListFormState = {
  listKey: "",
  name: "",
  description: "",
  fromName: "",
  replyTo: "",
  allowedOriginsText: "",
  doubleOptIn: true,
  status: "active",
};

function parseEmails(raw: string): string[] {
  return raw
    .split(/[\n,;]+/)
    .map((item) => item.trim())
    .filter((item) => item.length > 0);
}

function parseOrigins(raw: string): string[] {
  return raw
    .split(/\n+/)
    .map((item) => item.trim())
    .filter((item) => item.length > 0);
}

function formatDate(iso?: string): string {
  if (!iso) return "—";
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso;
  return date.toLocaleString();
}

function listStatusTone(status: ListStatus): StatusTone {
  return status === "active" ? "success" : "paused";
}

function subscriberStatusTone(status: SubscriberStatus): StatusTone {
  switch (status) {
    case "subscribed":
      return "success";
    case "pending":
      return "warning";
    case "bounced":
      return "error";
    default:
      return "idle";
  }
}

function issueStatusTone(status: IssueStatus): StatusTone {
  switch (status) {
    case "sent":
      return "success";
    case "sending":
      return "running";
    case "failed":
      return "error";
    default:
      return "idle";
  }
}

function deliveryStatusTone(status: DeliveryStatus): StatusTone {
  switch (status) {
    case "sent":
      return "success";
    case "pending":
      return "running";
    case "failed":
      return "error";
    default:
      return "paused";
  }
}

function isApiStatus(err: unknown, status: number): boolean {
  return err instanceof ApiError && err.status === status;
}

function renderInlineMarkdown(text: string): ReactNode[] {
  const parts: ReactNode[] = [];
  const tokenRegex = /(\*\*[^*]+\*\*|`[^`]+`)/g;
  let lastIndex = 0;
  let match: RegExpExecArray | null = tokenRegex.exec(text);
  let keyIndex = 0;

  while (match) {
    if (match.index > lastIndex) {
      parts.push(text.slice(lastIndex, match.index));
    }
    const token = match[0];
    if (token.startsWith("**") && token.endsWith("**")) {
      parts.push(<strong key={`b-${keyIndex++}`}>{token.slice(2, -2)}</strong>);
    } else if (token.startsWith("`") && token.endsWith("`")) {
      parts.push(
        <code
          key={`c-${keyIndex++}`}
          className="rounded bg-[var(--muted)] px-1 py-0.5 font-mono text-xs"
        >
          {token.slice(1, -1)}
        </code>,
      );
    }
    lastIndex = match.index + token.length;
    match = tokenRegex.exec(text);
  }

  if (lastIndex < text.length) {
    parts.push(text.slice(lastIndex));
  }
  return parts;
}

function MarkdownPreview({ source, emptyText }: { source: string; emptyText: string }) {
  const trimmed = source.trim();
  if (!trimmed) {
    return <p className="text-sm text-[var(--muted-foreground)]">{emptyText}</p>;
  }

  const lines = trimmed.split("\n");
  const blocks: ReactNode[] = [];
  let listItems: string[] = [];
  let blockIndex = 0;

  const flushList = () => {
    if (listItems.length === 0) return;
    blocks.push(
      <ul key={`ul-${blockIndex++}`} className="list-disc space-y-1 pl-5 text-sm text-[var(--foreground)]">
        {listItems.map((item, idx) => (
          <li key={idx}>{renderInlineMarkdown(item)}</li>
        ))}
      </ul>,
    );
    listItems = [];
  };

  for (const rawLine of lines) {
    const line = rawLine.trim();
    if (!line) {
      flushList();
      continue;
    }
    if (line.startsWith("### ")) {
      flushList();
      blocks.push(
        <h3 key={`h3-${blockIndex++}`} className="text-sm font-semibold text-[var(--foreground)]">
          {renderInlineMarkdown(line.slice(4))}
        </h3>,
      );
    } else if (line.startsWith("## ")) {
      flushList();
      blocks.push(
        <h2 key={`h2-${blockIndex++}`} className="text-base font-semibold text-[var(--foreground)]">
          {renderInlineMarkdown(line.slice(3))}
        </h2>,
      );
    } else if (line.startsWith("# ")) {
      flushList();
      blocks.push(
        <h1 key={`h1-${blockIndex++}`} className="text-lg font-semibold text-[var(--foreground)]">
          {renderInlineMarkdown(line.slice(2))}
        </h1>,
      );
    } else if (line.startsWith("- ") || line.startsWith("* ")) {
      listItems.push(line.slice(2));
    } else {
      flushList();
      blocks.push(
        <p key={`p-${blockIndex++}`} className="text-sm leading-relaxed text-[var(--foreground)]">
          {renderInlineMarkdown(line)}
        </p>,
      );
    }
  }
  flushList();

  return <div className="space-y-3">{blocks}</div>;
}

export default function NewsletterPage() {
  const { t } = useTranslation();

  const [activeTab, setActiveTab] = useState<ActiveTab>("lists");

  const [lists, setLists] = useState<NewsletterListDTO[]>([]);
  const [listsLoading, setListsLoading] = useState(true);
  const [listsError, setListsError] = useState<unknown>(null);
  const [selectedListId, setSelectedListId] = useState<number | null>(null);

  const [subscribers, setSubscribers] = useState<SubscriberDTO[]>([]);
  const [subscribersTotal, setSubscribersTotal] = useState(0);
  const [subscribersLoading, setSubscribersLoading] = useState(false);
  const [subscribersError, setSubscribersError] = useState<unknown>(null);
  const [subStatusFilter, setSubStatusFilter] = useState<SubscriberStatus | "">("");
  const [subSearchQuery, setSubSearchQuery] = useState("");
  const [subPage, setSubPage] = useState(1);

  const [issues, setIssues] = useState<IssueDTO[]>([]);
  const [issuesTotal, setIssuesTotal] = useState(0);
  const [issuesLoading, setIssuesLoading] = useState(false);
  const [issuesError, setIssuesError] = useState<unknown>(null);
  const [issuePage, setIssuePage] = useState(1);

  const [listModalOpen, setListModalOpen] = useState(false);
  const [editingList, setEditingList] = useState<NewsletterListDTO | null>(null);
  const [listForm, setListForm] = useState<ListFormState>(EMPTY_LIST_FORM);
  const [listFormError, setListFormError] = useState<unknown>(null);
  const [listSubmitting, setListSubmitting] = useState(false);

  const [importModalOpen, setImportModalOpen] = useState(false);
  const [importEmailsText, setImportEmailsText] = useState("");
  const [importSource, setImportSource] = useState("import");
  const [importPreview, setImportPreview] = useState<ImportSubscribersResult | null>(null);
  const [importError, setImportError] = useState<unknown>(null);
  const [importSubmitting, setImportSubmitting] = useState(false);

  const [issueModalOpen, setIssueModalOpen] = useState(false);
  const [editingIssue, setEditingIssue] = useState<IssueDTO | null>(null);
  const [issueSubject, setIssueSubject] = useState("");
  const [issueBodyMarkdown, setIssueBodyMarkdown] = useState("");
  const [issueEditorTab, setIssueEditorTab] = useState<"write" | "preview">("write");
  const [issueFormError, setIssueFormError] = useState<unknown>(null);
  const [issueSubmitting, setIssueSubmitting] = useState(false);

  const [testSendIssue, setTestSendIssue] = useState<IssueDTO | null>(null);
  const [testSendEmail, setTestSendEmail] = useState("");
  const [testSendError, setTestSendError] = useState<unknown>(null);
  const [testSending, setTestSending] = useState(false);

  const [deliveriesIssue, setDeliveriesIssue] = useState<IssueDTO | null>(null);
  const [deliveries, setDeliveries] = useState<DeliveryDTO[]>([]);
  const [deliveriesTotal, setDeliveriesTotal] = useState(0);
  const [deliveriesLoading, setDeliveriesLoading] = useState(false);
  const [deliveriesError, setDeliveriesError] = useState<unknown>(null);
  const [deliveriesPage, setDeliveriesPage] = useState(1);

  const loadLists = useCallback(async () => {
    setListsLoading(true);
    setListsError(null);
    try {
      const data = await newsletterApi.listLists();
      const nextLists = data.lists ?? [];
      setLists(nextLists);
      setSelectedListId((prev) => {
        if (prev !== null && nextLists.some((l) => l.id === prev)) {
          return prev;
        }
        return nextLists.length > 0 ? nextLists[0].id : null;
      });
    } catch (err) {
      setListsError(err);
    } finally {
      setListsLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadLists();
  }, [loadLists]);

  const loadSubscribers = useCallback(async () => {
    if (selectedListId === null) {
      setSubscribers([]);
      setSubscribersTotal(0);
      return;
    }
    setSubscribersLoading(true);
    setSubscribersError(null);
    try {
      const data = await newsletterApi.listSubscribers(selectedListId, {
        status: subStatusFilter,
        q: subSearchQuery.trim() || undefined,
        limit: PAGE_SIZE,
        offset: (subPage - 1) * PAGE_SIZE,
      });
      setSubscribers(data.subscribers ?? []);
      setSubscribersTotal(data.total ?? 0);
    } catch (err) {
      setSubscribersError(err);
    } finally {
      setSubscribersLoading(false);
    }
  }, [selectedListId, subStatusFilter, subSearchQuery, subPage]);

  useEffect(() => {
    if (activeTab === "subscribers") {
      void loadSubscribers();
    }
  }, [activeTab, loadSubscribers]);

  const loadIssues = useCallback(async () => {
    if (selectedListId === null) {
      setIssues([]);
      setIssuesTotal(0);
      return;
    }
    setIssuesLoading(true);
    setIssuesError(null);
    try {
      const data = await newsletterApi.listIssues(selectedListId, {
        limit: PAGE_SIZE,
        offset: (issuePage - 1) * PAGE_SIZE,
      });
      setIssues(data.issues ?? []);
      setIssuesTotal(data.total ?? 0);
    } catch (err) {
      setIssuesError(err);
    } finally {
      setIssuesLoading(false);
    }
  }, [selectedListId, issuePage]);

  useEffect(() => {
    if (activeTab === "issues") {
      void loadIssues();
    }
  }, [activeTab, loadIssues]);

  const loadDeliveries = useCallback(async (issueId: number, page: number) => {
    setDeliveriesLoading(true);
    setDeliveriesError(null);
    try {
      const data = await newsletterApi.listDeliveries(issueId, {
        limit: PAGE_SIZE,
        offset: (page - 1) * PAGE_SIZE,
      });
      setDeliveries(data.deliveries ?? []);
      setDeliveriesTotal(data.total ?? 0);
    } catch (err) {
      setDeliveriesError(err);
    } finally {
      setDeliveriesLoading(false);
    }
  }, []);

  useEffect(() => {
    if (deliveriesIssue) {
      void loadDeliveries(deliveriesIssue.id, deliveriesPage);
    }
  }, [deliveriesIssue, deliveriesPage, loadDeliveries]);

  const selectedList = useMemo(
    () => lists.find((item) => item.id === selectedListId) ?? null,
    [lists, selectedListId],
  );

  const activeListsCount = useMemo(
    () => lists.filter((item) => item.status === "active").length,
    [lists],
  );

  const totalSubscribersCount = useMemo(
    () => lists.reduce((sum, item) => sum + (item.subscriberCount ?? 0), 0),
    [lists],
  );

  const listSelectOptions = useMemo(
    () =>
      lists.map((item) => ({
        value: String(item.id),
        label: `${item.name} (${item.listKey})`,
      })),
    [lists],
  );

  const openCreateList = () => {
    setEditingList(null);
    setListForm(EMPTY_LIST_FORM);
    setListFormError(null);
    setListModalOpen(true);
  };

  const openEditList = (list: NewsletterListDTO) => {
    setEditingList(list);
    setListForm({
      listKey: list.listKey,
      name: list.name,
      description: list.description ?? "",
      fromName: list.fromName ?? "",
      replyTo: list.replyTo ?? "",
      allowedOriginsText: (list.allowedOrigins ?? []).join("\n"),
      doubleOptIn: Boolean(list.doubleOptIn),
      status: list.status,
    });
    setListFormError(null);
    setListModalOpen(true);
  };

  const handleSaveList = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setListFormError(null);

    const trimmedKey = listForm.listKey.trim();
    const trimmedName = listForm.name.trim();

    if (!editingList && !LIST_KEY_PATTERN.test(trimmedKey)) {
      setListFormError(t("newsletter.listKeyInvalid"));
      return;
    }
    if (!trimmedName) {
      setListFormError(t("newsletter.listNameRequired"));
      return;
    }

    setListSubmitting(true);
    try {
      const allowedOrigins = parseOrigins(listForm.allowedOriginsText);
      if (editingList) {
        await newsletterApi.updateList(editingList.id, {
          name: trimmedName,
          description: listForm.description.trim(),
          fromName: listForm.fromName.trim(),
          replyTo: listForm.replyTo.trim(),
          allowedOrigins,
          doubleOptIn: listForm.doubleOptIn,
          status: listForm.status,
        });
        toast.success(t("newsletter.listUpdated"));
      } else {
        const created = await newsletterApi.createList({
          listKey: trimmedKey,
          name: trimmedName,
          description: listForm.description.trim(),
          fromName: listForm.fromName.trim(),
          replyTo: listForm.replyTo.trim(),
          allowedOrigins,
          doubleOptIn: listForm.doubleOptIn,
          status: listForm.status,
        });
        setSelectedListId(created.id);
        toast.success(t("newsletter.listCreated"));
      }
      setListModalOpen(false);
      await loadLists();
    } catch (err) {
      setListFormError(err);
    } finally {
      setListSubmitting(false);
    }
  };

  const handleDeleteList = async (list: NewsletterListDTO) => {
    const ok = await confirmDialog({
      title: t("newsletter.deleteListConfirmTitle"),
      message: t("newsletter.deleteListConfirm", { name: list.name }),
      confirmLabel: t("newsletter.delete"),
      cancelLabel: t("newsletter.cancel"),
      danger: true,
    });
    if (!ok) return;

    try {
      await newsletterApi.deleteList(list.id);
      toast.success(t("newsletter.listDeleted"));
      await loadLists();
    } catch (err) {
      if (isApiStatus(err, 409)) {
        toast.error(t("newsletter.listDeleteConflict"));
      } else {
        toast.error(err instanceof Error ? err.message : t("newsletter.loadListsError"));
      }
    }
  };

  const openImportModal = () => {
    setImportEmailsText("");
    setImportSource("import");
    setImportPreview(null);
    setImportError(null);
    setImportModalOpen(true);
  };

  const runImport = async (dryRun: boolean) => {
    if (selectedListId === null) return;
    setImportError(null);

    const emails = parseEmails(importEmailsText);
    if (emails.length === 0) {
      setImportError(t("newsletter.importNoEmails"));
      return;
    }
    if (emails.length > MAX_IMPORT_EMAILS) {
      setImportError(t("newsletter.importTooMany"));
      return;
    }

    setImportSubmitting(true);
    try {
      const result = await newsletterApi.importSubscribers(selectedListId, {
        emails,
        source: importSource.trim() || "import",
        dryRun,
      });
      if (dryRun) {
        setImportPreview(result);
      } else {
        toast.success(
          t("newsletter.importAppliedSummary", {
            inserted: result.inserted,
            skipped: result.skipped,
            invalid: result.invalid,
          }),
        );
        setImportModalOpen(false);
        await Promise.all([loadSubscribers(), loadLists()]);
      }
    } catch (err) {
      setImportError(err);
    } finally {
      setImportSubmitting(false);
    }
  };

  const handleDeleteSubscriber = async (subscriber: SubscriberDTO) => {
    if (selectedListId === null) return;
    const ok = await confirmDialog({
      title: t("newsletter.deleteSubscriberConfirmTitle"),
      message: t("newsletter.deleteSubscriberConfirm", { email: subscriber.email }),
      confirmLabel: t("newsletter.deleteSubscriber"),
      cancelLabel: t("newsletter.cancel"),
      danger: true,
    });
    if (!ok) return;

    try {
      await newsletterApi.deleteSubscriber(selectedListId, subscriber.id);
      toast.success(t("newsletter.subscriberDeleted"));
      await Promise.all([loadSubscribers(), loadLists()]);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t("newsletter.loadSubscribersError"));
    }
  };

  const openCreateIssue = () => {
    setEditingIssue(null);
    setIssueSubject("");
    setIssueBodyMarkdown("");
    setIssueEditorTab("write");
    setIssueFormError(null);
    setIssueModalOpen(true);
  };

  const openEditIssue = (issue: IssueDTO) => {
    setEditingIssue(issue);
    setIssueSubject(issue.subject);
    setIssueBodyMarkdown(issue.bodyMarkdown);
    setIssueEditorTab("write");
    setIssueFormError(null);
    setIssueModalOpen(true);
  };

  const handleSaveIssue = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (selectedListId === null) return;
    setIssueFormError(null);

    const subject = issueSubject.trim();
    const bodyMarkdown = issueBodyMarkdown.trim();
    if (!subject) {
      setIssueFormError(t("newsletter.issueSubjectRequired"));
      return;
    }
    if (!bodyMarkdown) {
      setIssueFormError(t("newsletter.issueBodyRequired"));
      return;
    }

    setIssueSubmitting(true);
    try {
      if (editingIssue) {
        await newsletterApi.updateIssue(editingIssue.id, { subject, bodyMarkdown });
        toast.success(t("newsletter.issueUpdated"));
      } else {
        await newsletterApi.createIssue(selectedListId, { subject, bodyMarkdown });
        toast.success(t("newsletter.issueCreated"));
      }
      setIssueModalOpen(false);
      await loadIssues();
    } catch (err) {
      setIssueFormError(err);
    } finally {
      setIssueSubmitting(false);
    }
  };

  const handleDeleteIssue = async (issue: IssueDTO) => {
    const ok = await confirmDialog({
      title: t("newsletter.deleteIssueConfirmTitle"),
      message: t("newsletter.deleteIssueConfirm", { subject: issue.subject }),
      confirmLabel: t("newsletter.delete"),
      cancelLabel: t("newsletter.cancel"),
      danger: true,
    });
    if (!ok) return;

    try {
      await newsletterApi.deleteIssue(issue.id);
      toast.success(t("newsletter.issueDeleted"));
      await loadIssues();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : t("newsletter.loadIssuesError"));
    }
  };

  const openTestSend = (issue: IssueDTO) => {
    setTestSendIssue(issue);
    setTestSendEmail("");
    setTestSendError(null);
  };

  const handleTestSendSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!testSendIssue) return;
    setTestSendError(null);

    const email = testSendEmail.trim();
    if (!email) {
      setTestSendError(t("newsletter.testSendEmailRequired"));
      return;
    }

    setTestSending(true);
    try {
      await newsletterApi.testSendIssue(testSendIssue.id, { email });
      toast.success(t("newsletter.testSendSuccess", { email }));
      setTestSendIssue(null);
    } catch (err) {
      if (isApiStatus(err, 503)) {
        setTestSendError(t("newsletter.sendUnavailable"));
      } else {
        setTestSendError(err);
      }
    } finally {
      setTestSending(false);
    }
  };

  const handleSendIssue = async (issue: IssueDTO) => {
    const ok = await confirmDialog({
      title: t("newsletter.sendConfirmTitle"),
      message: t("newsletter.sendConfirmMessage", {
        subject: issue.subject,
        list: selectedList?.name ?? "",
      }),
      confirmLabel: t("newsletter.sendConfirmAction"),
      cancelLabel: t("newsletter.cancel"),
    });
    if (!ok) return;

    try {
      await newsletterApi.sendIssue(issue.id);
      toast.success(t("newsletter.issueSent"));
      await loadIssues();
    } catch (err) {
      if (isApiStatus(err, 503)) {
        toast.error(t("newsletter.sendUnavailable"));
      } else {
        toast.error(err instanceof Error ? err.message : t("newsletter.loadIssuesError"));
      }
    }
  };

  const openDeliveries = (issue: IssueDTO) => {
    setDeliveriesPage(1);
    setDeliveriesIssue(issue);
  };

  const subscriberStatusLabel = (status: SubscriberStatus): string => {
    switch (status) {
      case "subscribed":
        return t("newsletter.statusSubscribed");
      case "pending":
        return t("newsletter.statusPending");
      case "unsubscribed":
        return t("newsletter.statusUnsubscribed");
      case "bounced":
        return t("newsletter.statusBounced");
    }
  };

  const issueStatusLabel = (status: IssueStatus): string => {
    switch (status) {
      case "draft":
        return t("newsletter.statusDraft");
      case "sending":
        return t("newsletter.statusSending");
      case "sent":
        return t("newsletter.statusSent");
      case "failed":
        return t("newsletter.statusFailed");
    }
  };

  const deliveryStatusLabel = (status: DeliveryStatus): string => {
    switch (status) {
      case "pending":
        return t("newsletter.statusPending");
      case "sent":
        return t("newsletter.statusSent");
      case "failed":
        return t("newsletter.statusFailed");
      case "skipped":
        return t("newsletter.statusSkipped");
    }
  };

  if (listsError && !listsLoading) {
    return (
      <LoadFailure
        error={listsError}
        feature={t("newsletter.pageTitle")}
        description={t("newsletter.pageDesc")}
        errorText={t("newsletter.loadListsError")}
        onRetry={() => void loadLists()}
      />
    );
  }

  const headerAction =
    activeTab === "lists" ? (
      <Button variant="primary" onClick={openCreateList}>
        <Plus className="h-4 w-4" />
        {t("newsletter.createList")}
      </Button>
    ) : activeTab === "subscribers" && selectedList ? (
      <Button variant="primary" onClick={openImportModal}>
        <Upload className="h-4 w-4" />
        {t("newsletter.importSubscribers")}
      </Button>
    ) : activeTab === "issues" && selectedList ? (
      <Button variant="primary" onClick={openCreateIssue}>
        <Plus className="h-4 w-4" />
        {t("newsletter.createIssue")}
      </Button>
    ) : undefined;

  const subTotalPages = Math.max(1, Math.ceil(subscribersTotal / PAGE_SIZE));
  const issueTotalPages = Math.max(1, Math.ceil(issuesTotal / PAGE_SIZE));
  const deliveriesTotalPages = Math.max(1, Math.ceil(deliveriesTotal / PAGE_SIZE));

  return (
    <PageShell
      title={t("newsletter.pageTitle")}
      description={t("newsletter.pageDesc")}
      action={headerAction}
    >
      <div className="mb-6 grid grid-cols-1 gap-4 sm:grid-cols-3">
        <StatCard
          label={t("newsletter.statLists")}
          value={lists.length}
          icon={<ListIcon className="h-4 w-4" />}
        />
        <StatCard
          label={t("newsletter.statActiveLists")}
          value={activeListsCount}
          icon={<Mail className="h-4 w-4" />}
        />
        <StatCard
          label={t("newsletter.statSubscribers")}
          value={totalSubscribersCount}
          icon={<Users className="h-4 w-4" />}
        />
      </div>

      <TabBar
        value={activeTab}
        onValueChange={(value) => setActiveTab(value as ActiveTab)}
        ariaLabel={t("newsletter.pageTitle")}
        items={[
          {
            value: "lists",
            label: t("newsletter.tabLists"),
            icon: <ListIcon className="h-4 w-4" />,
            count: lists.length,
            testId: "newsletter-tab-lists",
          },
          {
            value: "subscribers",
            label: t("newsletter.tabSubscribers"),
            icon: <Users className="h-4 w-4" />,
            count: totalSubscribersCount,
            testId: "newsletter-tab-subscribers",
          },
          {
            value: "issues",
            label: t("newsletter.tabIssues"),
            icon: <Send className="h-4 w-4" />,
            testId: "newsletter-tab-issues",
          },
        ]}
      />

      {activeTab === "lists" && (
        <PageSection>
          <PageCard>
            {listsLoading ? (
              <TableSkeleton columnsCount={6} rowsCount={4} />
            ) : lists.length === 0 ? (
              <PageEmpty
                icon={<Mail className="h-6 w-6" />}
                title={t("newsletter.emptyLists")}
                action={
                  <Button variant="primary" onClick={openCreateList}>
                    <Plus className="h-4 w-4" />
                    {t("newsletter.createList")}
                  </Button>
                }
              />
            ) : (
              <Table>
                <THead>
                  <TR>
                    <TH>{t("newsletter.colListKey")}</TH>
                    <TH>{t("newsletter.colName")}</TH>
                    <TH>{t("newsletter.colStatus")}</TH>
                    <TH>{t("newsletter.colSubscribers")}</TH>
                    <TH>{t("newsletter.colDoubleOptIn")}</TH>
                    <TH className="text-right">{t("newsletter.colActions")}</TH>
                  </TR>
                </THead>
                <TBody>
                  {lists.map((list) => (
                    <TR key={list.id}>
                      <TD className="font-mono text-xs">{list.listKey}</TD>
                      <TD>
                        <div className="font-medium text-[var(--foreground)]">{list.name}</div>
                        {list.description ? (
                          <div className="text-xs text-[var(--muted-foreground)]">{list.description}</div>
                        ) : null}
                      </TD>
                      <TD>
                        <StatusBadge tone={listStatusTone(list.status)}>
                          {list.status === "active"
                            ? t("newsletter.statusActive")
                            : t("newsletter.statusInactive")}
                        </StatusBadge>
                      </TD>
                      <TD>{list.subscriberCount}</TD>
                      <TD>{list.doubleOptIn ? t("newsletter.yes") : t("newsletter.no")}</TD>
                      <TD className="text-right">
                        <div className="inline-flex items-center justify-end gap-1.5">
                          <Button
                            variant="ghost"
                            size="sm"
                            onClick={() => openEditList(list)}
                          >
                            <Pencil className="h-3.5 w-3.5" />
                            {t("newsletter.edit")}
                          </Button>
                          <Button
                            variant="danger"
                            size="sm"
                            onClick={() => void handleDeleteList(list)}
                          >
                            <Trash2 className="h-3.5 w-3.5" />
                            {t("newsletter.delete")}
                          </Button>
                        </div>
                      </TD>
                    </TR>
                  ))}
                </TBody>
              </Table>
            )}
          </PageCard>
        </PageSection>
      )}

      {activeTab === "subscribers" && (
        <PageSection>
          {lists.length === 0 && !listsLoading ? (
            <PageCard>
              <PageEmpty
                icon={<Users className="h-6 w-6" />}
                title={t("newsletter.noListSelected")}
                action={
                  <Button variant="primary" onClick={openCreateList}>
                    <Plus className="h-4 w-4" />
                    {t("newsletter.createList")}
                  </Button>
                }
              />
            </PageCard>
          ) : (
            <PageCard>
              <div className="flex flex-wrap items-center gap-3 border-b border-[var(--border)] p-4">
                <div className="min-w-[200px]">
                  <Select
                    aria-label={t("newsletter.selectList")}
                    value={selectedListId !== null ? String(selectedListId) : ""}
                    onValueChange={(value) => {
                      setSelectedListId(Number(value));
                      setSubPage(1);
                    }}
                    options={listSelectOptions}
                    placeholder={t("newsletter.selectListPlaceholder")}
                  />
                </div>
                <div className="min-w-[160px]">
                  <Select
                    aria-label={t("newsletter.colStatus")}
                    value={subStatusFilter}
                    onValueChange={(value) => {
                      setSubStatusFilter(value as SubscriberStatus | "");
                      setSubPage(1);
                    }}
                    options={[
                      { value: "", label: t("newsletter.filterAllStatuses") },
                      { value: "subscribed", label: t("newsletter.statusSubscribed") },
                      { value: "pending", label: t("newsletter.statusPending") },
                      { value: "unsubscribed", label: t("newsletter.statusUnsubscribed") },
                      { value: "bounced", label: t("newsletter.statusBounced") },
                    ]}
                  />
                </div>
                <div className="min-w-[220px] flex-1">
                  <Input
                    value={subSearchQuery}
                    onChange={(event) => {
                      setSubSearchQuery(event.target.value);
                      setSubPage(1);
                    }}
                    placeholder={t("newsletter.searchSubscribersPlaceholder")}
                  />
                </div>
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => void loadSubscribers()}
                >
                  <RefreshCw className="h-3.5 w-3.5" />
                  {t("newsletter.refresh")}
                </Button>
              </div>

              {subscribersError ? (
                <div className="p-4">
                  <Alert
                    variant="danger"
                    actions={
                      <Button variant="outline" size="sm" onClick={() => void loadSubscribers()}>
                        {t("newsletter.refresh")}
                      </Button>
                    }
                  >
                    {t("newsletter.loadSubscribersError")}
                  </Alert>
                </div>
              ) : subscribersLoading ? (
                <TableSkeleton columnsCount={5} rowsCount={5} />
              ) : subscribers.length === 0 ? (
                <PageEmpty
                  icon={<Users className="h-6 w-6" />}
                  title={t("newsletter.emptySubscribers")}
                />
              ) : (
                <>
                  <Table>
                    <THead>
                      <TR>
                        <TH>{t("newsletter.colEmail")}</TH>
                        <TH>{t("newsletter.colStatus")}</TH>
                        <TH>{t("newsletter.colSource")}</TH>
                        <TH>{t("newsletter.colSubscribedAt")}</TH>
                        <TH className="text-right">{t("newsletter.colActions")}</TH>
                      </TR>
                    </THead>
                    <TBody>
                      {subscribers.map((subscriber) => (
                        <TR key={subscriber.id}>
                          <TD className="font-mono text-xs">{subscriber.email}</TD>
                          <TD>
                            <StatusBadge tone={subscriberStatusTone(subscriber.status)}>
                              {subscriberStatusLabel(subscriber.status)}
                            </StatusBadge>
                          </TD>
                          <TD>{subscriber.source || "—"}</TD>
                          <TD className="text-xs text-[var(--muted-foreground)]">
                            {formatDate(subscriber.subscribedAt ?? subscriber.createdAt)}
                          </TD>
                          <TD className="text-right">
                            <Button
                              variant="danger"
                              size="sm"
                              onClick={() => void handleDeleteSubscriber(subscriber)}
                            >
                              <Trash2 className="h-3.5 w-3.5" />
                              {t("newsletter.deleteSubscriber")}
                            </Button>
                          </TD>
                        </TR>
                      ))}
                    </TBody>
                  </Table>
                  {subscribersTotal > PAGE_SIZE ? (
                    <div className="flex items-center justify-between border-t border-[var(--border)] px-4 py-3 text-xs text-[var(--muted-foreground)]">
                      <span>
                        {t("newsletter.pageInfo", { page: subPage, totalPages: subTotalPages })}
                      </span>
                      <div className="flex items-center gap-2">
                        <Button
                          variant="outline"
                          size="sm"
                          disabled={subPage <= 1}
                          onClick={() => setSubPage((p) => Math.max(1, p - 1))}
                        >
                          {t("newsletter.prevPage")}
                        </Button>
                        <Button
                          variant="outline"
                          size="sm"
                          disabled={subPage >= subTotalPages}
                          onClick={() => setSubPage((p) => Math.min(subTotalPages, p + 1))}
                        >
                          {t("newsletter.nextPage")}
                        </Button>
                      </div>
                    </div>
                  ) : null}
                </>
              )}
            </PageCard>
          )}
        </PageSection>
      )}

      {activeTab === "issues" && (
        <PageSection>
          {lists.length === 0 && !listsLoading ? (
            <PageCard>
              <PageEmpty
                icon={<Send className="h-6 w-6" />}
                title={t("newsletter.noListSelected")}
                action={
                  <Button variant="primary" onClick={openCreateList}>
                    <Plus className="h-4 w-4" />
                    {t("newsletter.createList")}
                  </Button>
                }
              />
            </PageCard>
          ) : (
            <PageCard>
              <div className="flex flex-wrap items-center justify-between gap-3 border-b border-[var(--border)] p-4">
                <div className="min-w-[200px]">
                  <Select
                    aria-label={t("newsletter.selectList")}
                    value={selectedListId !== null ? String(selectedListId) : ""}
                    onValueChange={(value) => {
                      setSelectedListId(Number(value));
                      setIssuePage(1);
                    }}
                    options={listSelectOptions}
                    placeholder={t("newsletter.selectListPlaceholder")}
                  />
                </div>
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => void loadIssues()}
                >
                  <RefreshCw className="h-3.5 w-3.5" />
                  {t("newsletter.refresh")}
                </Button>
              </div>

              {issuesError ? (
                <div className="p-4">
                  <Alert
                    variant="danger"
                    actions={
                      <Button variant="outline" size="sm" onClick={() => void loadIssues()}>
                        {t("newsletter.refresh")}
                      </Button>
                    }
                  >
                    {t("newsletter.loadIssuesError")}
                  </Alert>
                </div>
              ) : issuesLoading ? (
                <TableSkeleton columnsCount={5} rowsCount={4} />
              ) : issues.length === 0 ? (
                <PageEmpty
                  icon={<Send className="h-6 w-6" />}
                  title={t("newsletter.emptyIssues")}
                  action={
                    <Button variant="primary" onClick={openCreateIssue}>
                      <Plus className="h-4 w-4" />
                      {t("newsletter.createIssue")}
                    </Button>
                  }
                />
              ) : (
                <>
                  <Table>
                    <THead>
                      <TR>
                        <TH>{t("newsletter.colSubject")}</TH>
                        <TH>{t("newsletter.colStatus")}</TH>
                        <TH>{t("newsletter.colProgress")}</TH>
                        <TH>{t("newsletter.colSentAt")}</TH>
                        <TH className="text-right">{t("newsletter.colActions")}</TH>
                      </TR>
                    </THead>
                    <TBody>
                      {issues.map((issue) => (
                        <TR key={issue.id}>
                          <TD className="font-medium text-[var(--foreground)]">{issue.subject}</TD>
                          <TD>
                            <StatusBadge tone={issueStatusTone(issue.status)}>
                              {issueStatusLabel(issue.status)}
                            </StatusBadge>
                          </TD>
                          <TD className="text-xs text-[var(--muted-foreground)]">
                            {issue.sentCount} / {issue.totalCount}
                            {issue.failedCount > 0 ? ` (${issue.failedCount} ${t("newsletter.statusFailed")})` : ""}
                          </TD>
                          <TD className="text-xs text-[var(--muted-foreground)]">
                            {formatDate(issue.sentAt ?? issue.createdAt)}
                          </TD>
                          <TD className="text-right">
                            <div className="inline-flex flex-wrap items-center justify-end gap-1.5">
                              {issue.status === "draft" ? (
                                <>
                                  <Button
                                    variant="ghost"
                                    size="sm"
                                    onClick={() => openEditIssue(issue)}
                                  >
                                    <Pencil className="h-3.5 w-3.5" />
                                    {t("newsletter.edit")}
                                  </Button>
                                  <Button
                                    variant="outline"
                                    size="sm"
                                    onClick={() => openTestSend(issue)}
                                  >
                                    <FlaskConical className="h-3.5 w-3.5" />
                                    {t("newsletter.testSend")}
                                  </Button>
                                  <Button
                                    variant="primary"
                                    size="sm"
                                    onClick={() => void handleSendIssue(issue)}
                                  >
                                    <Send className="h-3.5 w-3.5" />
                                    {t("newsletter.sendIssue")}
                                  </Button>
                                  <Button
                                    variant="danger"
                                    size="sm"
                                    onClick={() => void handleDeleteIssue(issue)}
                                  >
                                    <Trash2 className="h-3.5 w-3.5" />
                                    {t("newsletter.delete")}
                                  </Button>
                                </>
                              ) : (
                                <Button
                                  variant="outline"
                                  size="sm"
                                  onClick={() => openDeliveries(issue)}
                                >
                                  <Eye className="h-3.5 w-3.5" />
                                  {t("newsletter.viewDeliveries")}
                                </Button>
                              )}
                            </div>
                          </TD>
                        </TR>
                      ))}
                    </TBody>
                  </Table>
                  {issuesTotal > PAGE_SIZE ? (
                    <div className="flex items-center justify-between border-t border-[var(--border)] px-4 py-3 text-xs text-[var(--muted-foreground)]">
                      <span>
                        {t("newsletter.pageInfo", { page: issuePage, totalPages: issueTotalPages })}
                      </span>
                      <div className="flex items-center gap-2">
                        <Button
                          variant="outline"
                          size="sm"
                          disabled={issuePage <= 1}
                          onClick={() => setIssuePage((p) => Math.max(1, p - 1))}
                        >
                          {t("newsletter.prevPage")}
                        </Button>
                        <Button
                          variant="outline"
                          size="sm"
                          disabled={issuePage >= issueTotalPages}
                          onClick={() => setIssuePage((p) => Math.min(issueTotalPages, p + 1))}
                        >
                          {t("newsletter.nextPage")}
                        </Button>
                      </div>
                    </div>
                  ) : null}
                </>
              )}
            </PageCard>
          )}
        </PageSection>
      )}

      {listModalOpen ? (
        <FormDialog
          title={editingList ? t("newsletter.editList") : t("newsletter.createList")}
          onClose={() => setListModalOpen(false)}
          onSubmit={(event) => void handleSaveList(event)}
          submitLabel={editingList ? t("newsletter.save") : t("newsletter.create")}
          submittingLabel={t("newsletter.saving")}
          cancelLabel={t("newsletter.cancel")}
          submitting={listSubmitting}
        >
          <div className="space-y-4">
            <FormError err={listFormError as string | { message?: string; status?: number } | null} />
            <Field label={t("newsletter.fieldListKey")} hint={t("newsletter.fieldListKeyHint")}>
              <Input
                value={listForm.listKey}
                disabled={Boolean(editingList)}
                onChange={(event) =>
                  setListForm((prev) => ({ ...prev, listKey: event.target.value }))
                }
                placeholder={t("newsletter.fieldListKeyPlaceholder")}
              />
            </Field>
            <Field label={t("newsletter.fieldName")}>
              <Input
                value={listForm.name}
                onChange={(event) =>
                  setListForm((prev) => ({ ...prev, name: event.target.value }))
                }
                placeholder={t("newsletter.fieldNamePlaceholder")}
              />
            </Field>
            <Field label={t("newsletter.fieldDescription")}>
              <Textarea
                rows={2}
                value={listForm.description}
                onChange={(event) =>
                  setListForm((prev) => ({ ...prev, description: event.target.value }))
                }
                placeholder={t("newsletter.fieldDescriptionPlaceholder")}
              />
            </Field>
            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
              <Field label={t("newsletter.fieldFromName")}>
                <Input
                  value={listForm.fromName}
                  onChange={(event) =>
                    setListForm((prev) => ({ ...prev, fromName: event.target.value }))
                  }
                  placeholder={t("newsletter.fieldFromNamePlaceholder")}
                />
              </Field>
              <Field label={t("newsletter.fieldReplyTo")}>
                <Input
                  type="email"
                  value={listForm.replyTo}
                  onChange={(event) =>
                    setListForm((prev) => ({ ...prev, replyTo: event.target.value }))
                  }
                  placeholder={t("newsletter.fieldReplyToPlaceholder")}
                />
              </Field>
            </div>
            <Field
              label={t("newsletter.fieldAllowedOrigins")}
              hint={t("newsletter.fieldAllowedOriginsHint")}
            >
              <Textarea
                rows={2}
                value={listForm.allowedOriginsText}
                onChange={(event) =>
                  setListForm((prev) => ({ ...prev, allowedOriginsText: event.target.value }))
                }
                placeholder={t("newsletter.fieldAllowedOriginsPlaceholder")}
              />
            </Field>
            <div className="flex items-center justify-between gap-4">
              <span className="text-sm text-[var(--foreground)]">{t("newsletter.fieldDoubleOptIn")}</span>
              <Switch
                aria-label={t("newsletter.fieldDoubleOptIn")}
                checked={listForm.doubleOptIn}
                onCheckedChange={(checked) =>
                  setListForm((prev) => ({ ...prev, doubleOptIn: checked }))
                }
              />
            </div>
            <Field label={t("newsletter.fieldStatus")}>
              <Select
                aria-label={t("newsletter.fieldStatus")}
                value={listForm.status}
                onValueChange={(value) =>
                  setListForm((prev) => ({ ...prev, status: value as ListStatus }))
                }
                options={[
                  { value: "active", label: t("newsletter.statusActive") },
                  { value: "inactive", label: t("newsletter.statusInactive") },
                ]}
              />
            </Field>
          </div>
        </FormDialog>
      ) : null}

      {importModalOpen ? (
        <Modal title={t("newsletter.importModalTitle")} onClose={() => setImportModalOpen(false)}>
          <div className="space-y-4">
            <FormError err={importError as string | { message?: string; status?: number } | null} />
            <Field label={t("newsletter.importEmailsLabel")} hint={t("newsletter.importEmailsHint")}>
              <Textarea
                rows={6}
                value={importEmailsText}
                onChange={(event) => {
                  setImportEmailsText(event.target.value);
                  setImportPreview(null);
                }}
                placeholder={t("newsletter.importEmailsPlaceholder")}
              />
            </Field>
            <Field label={t("newsletter.importSourceLabel")}>
              <Input
                value={importSource}
                onChange={(event) => setImportSource(event.target.value)}
                placeholder={t("newsletter.importSourcePlaceholder")}
              />
            </Field>
            {importPreview ? (
              <Alert variant="info">
                {t("newsletter.importPreviewSummary", {
                  inserted: importPreview.inserted,
                  skipped: importPreview.skipped,
                  invalid: importPreview.invalid,
                })}
              </Alert>
            ) : null}
            <div className="flex items-center justify-end gap-2 pt-2">
              <Button
                variant="outline"
                disabled={importSubmitting}
                onClick={() => setImportModalOpen(false)}
              >
                {t("newsletter.cancel")}
              </Button>
              <Button
                variant="secondary"
                disabled={importSubmitting}
                onClick={() => void runImport(true)}
              >
                {t("newsletter.importDryRun")}
              </Button>
              <Button
                variant="primary"
                disabled={importSubmitting}
                onClick={() => void runImport(false)}
              >
                {t("newsletter.importApply")}
              </Button>
            </div>
          </div>
        </Modal>
      ) : null}

      {issueModalOpen ? (
        <FormDialog
          title={editingIssue ? t("newsletter.editIssue") : t("newsletter.createIssue")}
          onClose={() => setIssueModalOpen(false)}
          onSubmit={(event) => void handleSaveIssue(event)}
          submitLabel={editingIssue ? t("newsletter.save") : t("newsletter.create")}
          submittingLabel={t("newsletter.saving")}
          cancelLabel={t("newsletter.cancel")}
          submitting={issueSubmitting}
          wide
        >
          <div className="space-y-4">
            <FormError err={issueFormError as string | { message?: string; status?: number } | null} />
            <Field label={t("newsletter.issueSubjectLabel")}>
              <Input
                value={issueSubject}
                onChange={(event) => setIssueSubject(event.target.value)}
                placeholder={t("newsletter.issueSubjectPlaceholder")}
              />
            </Field>
            <div className="space-y-2">
              <div className="flex items-center justify-between">
                <span className="text-sm font-medium text-[var(--foreground)]">
                  {t("newsletter.issueBodyLabel")}
                </span>
                <TabBar
                  size="sm"
                  value={issueEditorTab}
                  onValueChange={(value) => setIssueEditorTab(value as "write" | "preview")}
                  items={[
                    { value: "write", label: t("newsletter.issueWriteTab") },
                    { value: "preview", label: t("newsletter.issuePreviewTab") },
                  ]}
                />
              </div>
              {issueEditorTab === "write" ? (
                <Textarea
                  rows={12}
                  value={issueBodyMarkdown}
                  onChange={(event) => setIssueBodyMarkdown(event.target.value)}
                  placeholder={t("newsletter.issueBodyPlaceholder")}
                />
              ) : (
                <div className="min-h-[240px] rounded-md border border-[var(--border)] bg-[var(--background)] p-4">
                  <MarkdownPreview
                    source={issueBodyMarkdown}
                    emptyText={t("newsletter.issuePreviewEmpty")}
                  />
                </div>
              )}
            </div>
          </div>
        </FormDialog>
      ) : null}

      {testSendIssue ? (
        <FormDialog
          title={t("newsletter.testSendTitle")}
          onClose={() => setTestSendIssue(null)}
          onSubmit={(event) => void handleTestSendSubmit(event)}
          submitLabel={t("newsletter.testSendSubmit")}
          submittingLabel={t("newsletter.sending")}
          cancelLabel={t("newsletter.cancel")}
          submitting={testSending}
        >
          <div className="space-y-4">
            <FormError err={testSendError as string | { message?: string; status?: number } | null} />
            <Field label={t("newsletter.testSendEmailLabel")}>
              <Input
                type="email"
                value={testSendEmail}
                onChange={(event) => setTestSendEmail(event.target.value)}
                placeholder={t("newsletter.testSendEmailPlaceholder")}
              />
            </Field>
          </div>
        </FormDialog>
      ) : null}

      {deliveriesIssue ? (
        <Modal
          title={t("newsletter.deliveriesTitle", { subject: deliveriesIssue.subject })}
          onClose={() => setDeliveriesIssue(null)}
          wide
        >
          <div className="space-y-4">
            {deliveriesError ? (
              <Alert variant="danger">{t("newsletter.loadDeliveriesError")}</Alert>
            ) : deliveriesLoading ? (
              <TableSkeleton columnsCount={4} rowsCount={4} />
            ) : deliveries.length === 0 ? (
              <PageEmpty title={t("newsletter.emptyDeliveries")} />
            ) : (
              <>
                <Table>
                  <THead>
                    <TR>
                      <TH>{t("newsletter.colEmail")}</TH>
                      <TH>{t("newsletter.colStatus")}</TH>
                      <TH>{t("newsletter.colSentAt")}</TH>
                      <TH>{t("newsletter.colError")}</TH>
                    </TR>
                  </THead>
                  <TBody>
                    {deliveries.map((delivery) => (
                      <TR key={delivery.id}>
                        <TD className="font-mono text-xs">{delivery.email}</TD>
                        <TD>
                          <StatusBadge tone={deliveryStatusTone(delivery.status)}>
                            {deliveryStatusLabel(delivery.status)}
                          </StatusBadge>
                        </TD>
                        <TD className="text-xs text-[var(--muted-foreground)]">
                          {formatDate(delivery.sentAt ?? delivery.createdAt)}
                        </TD>
                        <TD className="text-xs text-[var(--muted-foreground)]">{delivery.error || "—"}</TD>
                      </TR>
                    ))}
                  </TBody>
                </Table>
                {deliveriesTotal > PAGE_SIZE ? (
                  <div className="flex items-center justify-between pt-2 text-xs text-[var(--muted-foreground)]">
                    <span>
                      {t("newsletter.pageInfo", {
                        page: deliveriesPage,
                        totalPages: deliveriesTotalPages,
                      })}
                    </span>
                    <div className="flex items-center gap-2">
                      <Button
                        variant="outline"
                        size="sm"
                        disabled={deliveriesPage <= 1}
                        onClick={() => setDeliveriesPage((p) => Math.max(1, p - 1))}
                      >
                        {t("newsletter.prevPage")}
                      </Button>
                      <Button
                        variant="outline"
                        size="sm"
                        disabled={deliveriesPage >= deliveriesTotalPages}
                        onClick={() =>
                          setDeliveriesPage((p) => Math.min(deliveriesTotalPages, p + 1))
                        }
                      >
                        {t("newsletter.nextPage")}
                      </Button>
                    </div>
                  </div>
                ) : null}
              </>
            )}
            <div className="flex justify-end">
              <Button variant="outline" onClick={() => setDeliveriesIssue(null)}>
                {t("newsletter.close")}
              </Button>
            </div>
          </div>
        </Modal>
      ) : null}
    </PageShell>
  );
}
