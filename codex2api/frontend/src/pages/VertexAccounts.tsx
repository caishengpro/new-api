import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { ChangeEvent, ReactNode } from "react";
import { useTranslation } from "react-i18next";
import {
  Download,
  FileJson,
  KeyRound,
  Loader2,
  Pencil,
  Plus,
  Power,
  PowerOff,
  RefreshCw,
  Search,
  Sliders,
  Trash2,
  Upload,
  Zap,
} from "lucide-react";

import { api } from "../api";
import type { NamedBlob, ProxyRow } from "../api";
import type {
  APIKeyRow,
  AccountGroup,
  AccountListSummary,
  AccountRow,
  AccountsPageParams,
  VertexAuthKind,
} from "../types";
import AccountGroupFilterSelect, {
  EMPTY_ACCOUNT_GROUP_FILTER,
  isAccountGroupFilterEmpty,
  pruneAccountGroupFilter,
} from "../components/AccountGroupFilterSelect";
import type { AccountGroupFilterValue } from "../components/AccountGroupFilterSelect";
import { AccountGroupManagerModal } from "../components/AccountGroupManagerModal";
import AccountGroupMultiSelect from "../components/AccountGroupMultiSelect";
import AccountProxyBadge from "../components/AccountProxyBadge";
import AccountProxyQuickEditor from "../components/AccountProxyQuickEditor";
import { accountStateTableRowClass } from "../components/AccountStateOverlay";
import APIKeyMultiSelect from "../components/APIKeyMultiSelect";
import BatchAccountGroupModal from "../components/BatchAccountGroupModal";
import ChannelLogo from "../components/ChannelLogo";
import ChipInput from "../components/ChipInput";
import { CompactStat } from "../components/CompactStat";
import Modal from "../components/Modal";
import PageHeader from "../components/PageHeader";
import Pagination from "../components/Pagination";
import { ProxyField } from "../components/ProxyField";
import { SegmentedTabs } from "../components/SegmentedTabs";
import StateShell from "../components/StateShell";
import StatusBadge from "../components/StatusBadge";
import TestConnectionModal from "../components/TestConnectionModal";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { FilterChipBar } from "@/components/ui/beautiful";
import { useConfirmDialog } from "../hooks/useConfirmDialog";
import { DEFAULT_PAGE_SIZE_OPTIONS, usePersistedPageSize } from "../hooks/usePersistedPageSize";
import { useToast } from "../hooks/useToast";
import { buildProxyBindingContext } from "../lib/accountProxyBinding";
import { getAccountStatusBadgeStatus } from "../lib/usageFormat";
import { cn } from "@/lib/utils";
import { getErrorMessage } from "../utils/error";

const TEXTAREA_CLASS =
  "flex min-h-[168px] w-full resize-y rounded-lg border border-input bg-background px-3 py-2.5 font-mono text-xs leading-relaxed text-foreground shadow-2xs transition-colors placeholder:text-muted-foreground/80 focus-visible:border-ring focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50 dark:bg-input/30";

// 常用 Vertex 区域:global 走无前缀主机名,其余是 {region}-aiplatform.googleapis.com。
const REGION_OPTIONS = [
  "global",
  "us-central1",
  "us-east5",
  "us-west1",
  "europe-west1",
  "europe-west4",
  "asia-east1",
  "asia-northeast1",
  "asia-southeast1",
];

const STATUS_OPTIONS = [
  { value: "all", labelKey: "accounts.vertex.statusAll" },
  { value: "normal", labelKey: "accounts.vertex.statusNormal" },
  { value: "rate_limited", labelKey: "accounts.vertex.statusRateLimited" },
  { value: "abnormal", labelKey: "accounts.vertex.statusAbnormal" },
  { value: "disabled", labelKey: "accounts.vertex.statusDisabled" },
];

function downloadNamedBlob(payload: NamedBlob, fallbackName: string): void {
  const objectURL = URL.createObjectURL(payload.blob);
  const anchor = document.createElement("a");
  anchor.href = objectURL;
  anchor.download = payload.filename || fallbackName;
  anchor.rel = "noopener";
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
  window.setTimeout(() => URL.revokeObjectURL(objectURL), 1000);
}

function accountLabel(account: AccountRow): string {
  return account.name || account.email || `#${account.id}`;
}

function vertexAuthKind(account: AccountRow): VertexAuthKind {
  return account.vertex_auth_kind === "api_key" ? "api_key" : "service_account";
}

export default function VertexAccounts({ headerSlot }: { headerSlot?: ReactNode }) {
  const { t } = useTranslation();
  const { showToast } = useToast();
  const { confirm, confirmDialog } = useConfirmDialog();

  const [accounts, setAccounts] = useState<AccountRow[]>([]);
  const [summary, setSummary] = useState<AccountListSummary | null>(null);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(true);
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = usePersistedPageSize("vertex-accounts", 20, DEFAULT_PAGE_SIZE_OPTIONS);

  const [searchInput, setSearchInput] = useState("");
  const [search, setSearch] = useState("");
  const [statusFilter, setStatusFilter] = useState("all");
  const [kindFilter, setKindFilter] = useState<"all" | VertexAuthKind>("all");
  const [groupFilter, setGroupFilter] = useState<AccountGroupFilterValue>(EMPTY_ACCOUNT_GROUP_FILTER);

  const [groups, setGroups] = useState<AccountGroup[]>([]);
  const [proxies, setProxies] = useState<ProxyRow[]>([]);
  const [apiKeys, setApiKeys] = useState<APIKeyRow[]>([]);
  const [selectedIds, setSelectedIds] = useState<Set<number>>(new Set());
  const [exporting, setExporting] = useState(false);

  const [showAddModal, setShowAddModal] = useState(false);
  const [addTab, setAddTab] = useState<"single" | "import">("single");
  const [addSubmitting, setAddSubmitting] = useState(false);
  const [addName, setAddName] = useState("");
  const [addAuthKind, setAddAuthKind] = useState<VertexAuthKind>("service_account");
  const [addServiceAccountJSON, setAddServiceAccountJSON] = useState("");
  const [addAPIKey, setAddAPIKey] = useState("");
  const [showAddAPIKey, setShowAddAPIKey] = useState(false);
  const [addRegion, setAddRegion] = useState("global");
  const [addBaseURL, setAddBaseURL] = useState("");
  const [addProxyURL, setAddProxyURL] = useState("");
  const [addModels, setAddModels] = useState<string[]>([]);
  const [addModelOptions, setAddModelOptions] = useState<string[]>([]);
  const [addModelMapping, setAddModelMapping] = useState("");
  const [addCustomHeadersText, setAddCustomHeadersText] = useState("");
  const [addAdvancedOpen, setAddAdvancedOpen] = useState(false);
  const saFileRef = useRef<HTMLInputElement | null>(null);

  const [importContent, setImportContent] = useState("");
  const [importRegion, setImportRegion] = useState("global");
  const [importProxyURL, setImportProxyURL] = useState("");
  const importFileRef = useRef<HTMLInputElement | null>(null);

  const [editingAccount, setEditingAccount] = useState<AccountRow | null>(null);
  const [editSaving, setEditSaving] = useState(false);
  const [editName, setEditName] = useState("");
  const [editServiceAccountJSON, setEditServiceAccountJSON] = useState("");
  const [editAPIKey, setEditAPIKey] = useState("");
  const [showEditAPIKey, setShowEditAPIKey] = useState(false);
  const [editRegion, setEditRegion] = useState("global");
  const [editBaseURL, setEditBaseURL] = useState("");
  const [editProxyURL, setEditProxyURL] = useState("");
  const [editModels, setEditModels] = useState<string[]>([]);
  const [editModelOptions, setEditModelOptions] = useState<string[]>([]);
  const [editModelMapping, setEditModelMapping] = useState("");
  const [editCustomHeadersText, setEditCustomHeadersText] = useState("");
  const [editGroupIDs, setEditGroupIDs] = useState<number[]>([]);
  const [editAllowedKeyIDs, setEditAllowedKeyIDs] = useState<number[]>([]);
  const [editAdvancedOpen, setEditAdvancedOpen] = useState(false);

  const [testingAccount, setTestingAccount] = useState<AccountRow | null>(null);
  const [quickProxyAccount, setQuickProxyAccount] = useState<AccountRow | null>(null);
  const [showGroupManager, setShowGroupManager] = useState(false);
  const [showBatchGroupModal, setShowBatchGroupModal] = useState(false);

  const vertexGroups = useMemo(() => groups.filter((g) => (g.channel || "codex") === "vertex"), [groups]);
  const proxyBindingContext = useMemo(() => buildProxyBindingContext({ proxies, groups }), [proxies, groups]);

  useEffect(() => {
    const timer = window.setTimeout(() => {
      setSearch(searchInput.trim());
      setPage(1);
    }, 250);
    return () => window.clearTimeout(timer);
  }, [searchInput]);

  const loadAux = useCallback(async () => {
    try {
      const [gRes, pRes, kRes] = await Promise.all([
        api.listAccountGroups().catch(() => ({ groups: [] as AccountGroup[] })),
        api.listProxies().catch(() => ({ proxies: [] as ProxyRow[] })),
        api.getAPIKeys().catch(() => ({ keys: [] as APIKeyRow[] })),
      ]);
      setGroups(gRes.groups || []);
      setProxies(pRes.proxies || []);
      setApiKeys(kRes.keys || []);
    } catch {
      // 辅助数据失败不阻塞主列表
    }
  }, []);

  const loadAccounts = useCallback(async () => {
    setLoading(true);
    try {
      const params: AccountsPageParams = { channel: "vertex", page, pageSize };
      if (search) params.search = search;
      if (statusFilter !== "all") params.status = statusFilter;
      if (kindFilter !== "all") params.authKind = kindFilter;
      if (!isAccountGroupFilterEmpty(groupFilter)) {
        if (groupFilter.ungrouped) params.ungrouped = true;
        else if (groupFilter.include.length > 0) params.groupInclude = groupFilter.include;
        if (groupFilter.exclude.length > 0) params.groupExclude = groupFilter.exclude;
      }
      const res = await api.getAccountsPage(params);
      setAccounts(res.accounts || []);
      setTotal(res.total || 0);
      setSummary(res.summary || null);
      setSelectedIds(new Set());
    } catch (err) {
      showToast(getErrorMessage(err), "error");
    } finally {
      setLoading(false);
    }
  }, [page, pageSize, search, statusFilter, kindFilter, groupFilter, showToast]);

  useEffect(() => {
    void loadAux();
  }, [loadAux]);

  useEffect(() => {
    void loadAccounts();
  }, [loadAccounts]);

  useEffect(() => {
    setGroupFilter((prev) => pruneAccountGroupFilter(prev, vertexGroups));
  }, [vertexGroups]);

  const loadModelOptions = useCallback(async (accountId?: number) => {
    try {
      const res = await api.fetchVertexModels({ account_id: accountId ?? 0 });
      return res.models || [];
    } catch {
      return [];
    }
  }, []);

  const resetAddForm = () => {
    setAddName("");
    setAddAuthKind("service_account");
    setAddServiceAccountJSON("");
    setAddAPIKey("");
    setShowAddAPIKey(false);
    setAddRegion("global");
    setAddBaseURL("");
    setAddProxyURL("");
    setAddModels([]);
    setAddModelOptions([]);
    setAddModelMapping("");
    setAddCustomHeadersText("");
    setAddAdvancedOpen(false);
    setImportContent("");
    setImportRegion("global");
    setImportProxyURL("");
  };

  const openAddModal = async () => {
    setAddTab("single");
    setShowAddModal(true);
    const models = await loadModelOptions();
    setAddModelOptions(models);
  };

  const handleServiceAccountFile = async (event: ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0];
    if (!file) return;
    try {
      const text = await file.text();
      setAddServiceAccountJSON(text);
      const parsed = JSON.parse(text) as { project_id?: string; client_email?: string };
      if (!addName.trim()) setAddName(parsed.project_id || parsed.client_email || "");
    } catch (err) {
      showToast(getErrorMessage(err), "error");
    } finally {
      event.target.value = "";
    }
  };

  const handleAddSingle = async () => {
    if (addAuthKind === "service_account" && !addServiceAccountJSON.trim()) {
      showToast(t("accounts.vertex.serviceAccountRequired"), "warning");
      return;
    }
    if (addAuthKind === "api_key" && !addAPIKey.trim()) {
      showToast(t("accounts.vertex.apiKeyRequired"), "warning");
      return;
    }
    setAddSubmitting(true);
    try {
      let headers: Record<string, string> | undefined;
      if (addCustomHeadersText.trim()) {
        headers = JSON.parse(addCustomHeadersText) as Record<string, string>;
      }
      const res = await api.addVertexAccount({
        name: addName.trim() || undefined,
        service_account_json: addAuthKind === "service_account" ? addServiceAccountJSON.trim() : undefined,
        api_key: addAuthKind === "api_key" ? addAPIKey.trim() : undefined,
        region: addRegion,
        base_url: addBaseURL.trim() || undefined,
        proxy_url: addProxyURL.trim() || undefined,
        models: addModels.length > 0 ? addModels : undefined,
        model_mapping: addModelMapping.trim() || undefined,
        custom_headers: headers,
      });
      showToast(t("accounts.vertex.addedAccount", { name: res.name }), "success");
      setShowAddModal(false);
      resetAddForm();
      void loadAccounts();
    } catch (err) {
      showToast(getErrorMessage(err), "error");
    } finally {
      setAddSubmitting(false);
    }
  };

  const handleBatchImport = async () => {
    if (!importContent.trim()) {
      showToast(t("accounts.vertex.importContentRequired"), "warning");
      return;
    }
    setAddSubmitting(true);
    try {
      const res = await api.importVertexAccounts({
        content: importContent,
        region: importRegion,
        proxy_url: importProxyURL.trim() || undefined,
      });
      showToast(
        t("accounts.vertex.importDone", { imported: res.imported, duplicates: res.duplicates, failed: res.failed }),
        res.failed > 0 && res.imported === 0 ? "error" : "success",
      );
      if (res.imported > 0) {
        setShowAddModal(false);
        resetAddForm();
        void loadAccounts();
      }
    } catch (err) {
      showToast(getErrorMessage(err), "error");
    } finally {
      setAddSubmitting(false);
    }
  };

  const handleImportFile = async (event: ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0];
    if (!file) return;
    try {
      setImportContent(await file.text());
    } catch (err) {
      showToast(getErrorMessage(err), "error");
    } finally {
      event.target.value = "";
    }
  };

  const openEditModal = async (account: AccountRow) => {
    setEditingAccount(account);
    setEditName(account.name || "");
    setEditServiceAccountJSON("");
    setEditAPIKey("");
    setShowEditAPIKey(false);
    setEditRegion(account.vertex_region || "global");
    setEditBaseURL(account.base_url || "");
    setEditProxyURL(account.proxy_url || "");
    setEditModels(account.models ?? []);
    setEditModelMapping(account.model_mapping || "");
    setEditGroupIDs(account.group_ids || []);
    setEditAllowedKeyIDs(account.allowed_api_key_ids || []);
    setEditAdvancedOpen(false);
    setEditCustomHeadersText(
      account.custom_headers && Object.keys(account.custom_headers).length > 0
        ? JSON.stringify(account.custom_headers, null, 2)
        : "",
    );
    const models = await loadModelOptions(account.id);
    setEditModelOptions(models);
  };

  const handleSaveEdit = async () => {
    if (!editingAccount) return;
    setEditSaving(true);
    try {
      let headers: Record<string, string> | undefined;
      if (editCustomHeadersText.trim()) {
        headers = JSON.parse(editCustomHeadersText) as Record<string, string>;
      }
      await api.updateVertexAccount(editingAccount.id, {
        name: editName.trim() || undefined,
        service_account_json: editServiceAccountJSON.trim() || undefined,
        api_key: editAPIKey.trim() || undefined,
        region: editRegion,
        base_url: editBaseURL.trim(),
        proxy_url: editProxyURL.trim(),
        models: editModels,
        model_mapping: editModelMapping.trim(),
        custom_headers: headers ?? {},
      });
      await api.updateAccountScheduler(editingAccount.id, {
        group_ids: editGroupIDs,
        allowed_api_key_ids: editAllowedKeyIDs,
      });
      showToast(t("accounts.vertex.savedConfig"), "success");
      setEditingAccount(null);
      void loadAccounts();
    } catch (err) {
      showToast(getErrorMessage(err), "error");
    } finally {
      setEditSaving(false);
    }
  };

  const handleExport = async (ids?: number[]) => {
    setExporting(true);
    try {
      const payload = await api.exportVertexAccounts(ids);
      downloadNamedBlob(payload, "vertex-accounts.json");
      showToast(t("accounts.vertex.exported"), "success");
    } catch (err) {
      showToast(getErrorMessage(err), "error");
    } finally {
      setExporting(false);
    }
  };

  const handleToggleEnabled = async (account: AccountRow) => {
    try {
      await api.toggleAccountEnabled(account.id, !account.enabled);
      showToast(account.enabled ? t("accounts.vertex.schedulingPaused") : t("accounts.vertex.schedulingResumed"), "success");
      void loadAccounts();
    } catch (err) {
      showToast(getErrorMessage(err), "error");
    }
  };

  const handleDeleteOne = async (account: AccountRow) => {
    const ok = await confirm({
      title: t("accounts.vertex.deleteTitle"),
      description: t("accounts.vertex.deleteConfirm", { name: accountLabel(account) }),
      confirmText: t("common.delete"),
      confirmVariant: "destructive",
    });
    if (!ok) return;
    try {
      await api.deleteAccount(account.id);
      showToast(t("accounts.vertex.deleted"), "success");
      void loadAccounts();
    } catch (err) {
      showToast(getErrorMessage(err), "error");
    }
  };

  const handleBatchDelete = async () => {
    const ids = Array.from(selectedIds);
    if (ids.length === 0) return;
    const ok = await confirm({
      title: t("accounts.vertex.batchDeleteTitle"),
      description: t("accounts.vertex.batchDeleteConfirm", { count: ids.length }),
      confirmText: t("common.delete"),
      confirmVariant: "destructive",
    });
    if (!ok) return;
    try {
      await api.batchDeleteAccounts(ids);
      showToast(t("accounts.vertex.batchDeleted", { count: ids.length }), "success");
      void loadAccounts();
    } catch (err) {
      showToast(getErrorMessage(err), "error");
    }
  };

  const handleBatchEnabled = async (enabled: boolean) => {
    const ids = Array.from(selectedIds);
    if (ids.length === 0) return;
    try {
      await api.batchUpdateAccounts({ ids, enabled });
      showToast(
        enabled ? t("accounts.vertex.batchEnabled", { count: ids.length }) : t("accounts.vertex.batchPaused", { count: ids.length }),
        "success",
      );
      void loadAccounts();
    } catch (err) {
      showToast(getErrorMessage(err), "error");
    }
  };

  const allSelected = accounts.length > 0 && accounts.every((a) => selectedIds.has(a.id));
  const toggleSelectAll = () => {
    setSelectedIds(allSelected ? new Set() : new Set(accounts.map((a) => a.id)));
  };

  const saCount = summary?.vertex_auth_kinds?.service_account ?? 0;
  const apiKeyCount = summary?.vertex_auth_kinds?.api_key ?? 0;
  const totalPages = Math.max(1, Math.ceil(total / Math.max(1, pageSize)));
  const regionOptions = useMemo(() => {
    const set = new Set(REGION_OPTIONS);
    for (const acc of accounts) if (acc.vertex_region) set.add(acc.vertex_region);
    return Array.from(set);
  }, [accounts]);

  return (
    <div className="space-y-4">
      <PageHeader
        title={t("accounts.vertex.pageTitle")}
        description={t("accounts.vertex.pageDesc")}
        titleAdornment={headerSlot}
        hideTitle={Boolean(headerSlot)}
        actionsBelow={Boolean(headerSlot)}
        actions={
          <div className="flex flex-wrap items-center gap-2">
            <Button variant="outline" size="sm" onClick={() => setShowGroupManager(true)}>
              <Sliders className="mr-1.5 size-3.5" /> {t("accounts.vertex.groupManage")}
            </Button>
            <Button variant="outline" size="sm" disabled={exporting} onClick={() => void handleExport()}>
              <Download className="mr-1.5 size-3.5" /> {t("accounts.export")}
            </Button>
            <Button size="sm" onClick={() => void openAddModal()}>
              <Plus className="mr-1.5 size-3.5" /> {t("accounts.vertex.addAccount")}
            </Button>
          </div>
        }
      />

      {summary && (
        <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-6">
          <CompactStat label={t("accounts.vertex.statTotal")} value={summary.total} tone="neutral" />
          <CompactStat label={t("accounts.vertex.statNormal")} value={summary.normal} tone="success" />
          <CompactStat label={t("accounts.vertex.statRateLimited")} value={summary.rate_limited} tone="warning" />
          <CompactStat label={t("accounts.vertex.statAbnormal")} value={summary.abnormal} tone="danger" />
          <CompactStat label={t("accounts.vertex.statServiceAccount")} value={saCount} tone="neutral" />
          <CompactStat label={t("accounts.vertex.statAPIKey")} value={apiKeyCount} tone="neutral" />
        </div>
      )}

      <Card>
        <CardContent className="space-y-3 pt-4">
          <div className="flex flex-wrap items-center gap-2">
            <div className="relative">
              <Search className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground" />
              <Input
                value={searchInput}
                onChange={(e) => setSearchInput(e.target.value)}
                placeholder={t("accounts.vertex.searchPlaceholder")}
                className="h-8 pl-8 text-xs"
              />
            </div>

            <FilterChipBar
              value={kindFilter}
              onChange={(next) => {
                setKindFilter(next);
                setPage(1);
              }}
              options={[
                { value: "all", label: t("common.all"), count: summary?.total ?? total },
                {
                  value: "service_account",
                  label: t("accounts.vertex.kindServiceAccount"),
                  count: saCount,
                  dotClassName: "bg-emerald-500",
                },
                { value: "api_key", label: t("accounts.vertex.kindAPIKey"), count: apiKeyCount, dotClassName: "bg-sky-500" },
              ]}
            />

            <Select
              value={statusFilter}
              onValueChange={(value) => {
                setStatusFilter(value);
                setPage(1);
              }}
              options={STATUS_OPTIONS.map((o) => ({ value: o.value, label: t(o.labelKey) }))}
              compact
              className="w-32"
            />

            <AccountGroupFilterSelect
              groups={vertexGroups}
              value={groupFilter}
              onChange={(next) => {
                setGroupFilter(next);
                setPage(1);
              }}
            />

            <Button variant="ghost" size="sm" className="h-8 px-2" onClick={() => void loadAccounts()} title={t("common.refresh")}>
              <RefreshCw className={cn("size-3.5", loading && "animate-spin")} />
            </Button>
          </div>

          {selectedIds.size > 0 && (
            <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-primary/20 bg-primary/5 px-3 py-2 text-xs">
              <span className="font-medium">{t("accounts.vertex.selectedCount", { count: selectedIds.size })}</span>
              <div className="flex flex-wrap items-center gap-1.5">
                <Button size="sm" variant="outline" className="h-7 text-xs" onClick={() => void handleBatchEnabled(true)}>
                  <Power className="mr-1 size-3" /> {t("accounts.enable")}
                </Button>
                <Button size="sm" variant="outline" className="h-7 text-xs" onClick={() => void handleBatchEnabled(false)}>
                  <PowerOff className="mr-1 size-3" /> {t("accounts.vertex.pause")}
                </Button>
                <Button size="sm" variant="outline" className="h-7 text-xs" onClick={() => setShowBatchGroupModal(true)}>
                  <Sliders className="mr-1 size-3" /> {t("accounts.vertex.assignGroup")}
                </Button>
                <Button size="sm" variant="outline" className="h-7 text-xs" onClick={() => void handleExport(Array.from(selectedIds))}>
                  <Download className="mr-1 size-3" /> {t("accounts.vertex.exportSelected")}
                </Button>
                <Button size="sm" variant="destructive" className="h-7 text-xs" onClick={() => void handleBatchDelete()}>
                  <Trash2 className="mr-1 size-3" /> {t("common.delete")}
                </Button>
              </div>
            </div>
          )}

          <StateShell
            loading={loading && accounts.length === 0}
            isEmpty={!loading && accounts.length === 0}
            emptyIcon={<ChannelLogo channel="vertex" size={28} />}
            emptyTitle={t("accounts.vertex.emptyTitle")}
            emptyDescription={t("accounts.vertex.emptyDesc")}
            action={
              <Button size="sm" onClick={() => void openAddModal()}>
                <Plus className="mr-1.5 size-3.5" /> {t("accounts.vertex.addTitle")}
              </Button>
            }
          >
            <div className="overflow-x-auto">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead className="w-9">
                      <input type="checkbox" checked={allSelected} onChange={toggleSelectAll} aria-label={t("accounts.selectAll")} />
                    </TableHead>
                    <TableHead>{t("accounts.vertex.colAccount")}</TableHead>
                    <TableHead>{t("accounts.vertex.colStatus")}</TableHead>
                    <TableHead>{t("accounts.vertex.colRegion")}</TableHead>
                    <TableHead>{t("accounts.vertex.colModels")}</TableHead>
                    <TableHead>{t("accounts.vertex.colProxy")}</TableHead>
                    <TableHead className="text-right">{t("common.actions")}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {accounts.map((acc) => {
                    const kind = vertexAuthKind(acc);
                    return (
                      <TableRow key={acc.id} className={cn("relative", accountStateTableRowClass(acc))}>
                        <TableCell>
                          <input
                            type="checkbox"
                            checked={selectedIds.has(acc.id)}
                            onChange={() =>
                              setSelectedIds((prev) => {
                                const next = new Set(prev);
                                if (next.has(acc.id)) next.delete(acc.id);
                                else next.add(acc.id);
                                return next;
                              })
                            }
                          />
                        </TableCell>
                        <TableCell>
                          <div className="flex items-start gap-2">
                            <ChannelLogo channel="vertex" size={16} className="mt-0.5 shrink-0" />
                            <div className="min-w-0">
                              <div className="flex flex-wrap items-center gap-1.5">
                                <span className="truncate font-medium text-foreground">{accountLabel(acc)}</span>
                                <span
                                  className={cn(
                                    "inline-flex items-center rounded px-1.5 py-0.5 text-[10px] font-semibold uppercase",
                                    kind === "api_key"
                                      ? "bg-sky-500/15 text-sky-700 dark:text-sky-300"
                                      : "bg-emerald-500/15 text-emerald-700 dark:text-emerald-300",
                                  )}
                                >
                                  {kind === "api_key" ? t("accounts.vertex.kindAPIKey") : t("accounts.vertex.kindServiceAccount")}
                                </span>
                              </div>
                              <div className="truncate font-mono text-[11px] text-muted-foreground">
                                {acc.vertex_project_id
                                  ? `${acc.vertex_project_id} · ${acc.vertex_client_email || ""}`
                                  : acc.email || ""}
                              </div>
                            </div>
                          </div>
                        </TableCell>
                        <TableCell>
                          <StatusBadge status={getAccountStatusBadgeStatus(acc)} />
                        </TableCell>
                        <TableCell className="font-mono text-xs">{acc.vertex_region || "global"}</TableCell>
                        <TableCell className="text-xs">
                          {acc.models?.length ? t("accounts.vertex.allowlistCount", { count: acc.models.length }) : t("accounts.vertex.defaultCatalog")}
                        </TableCell>
                        <TableCell>
                          <AccountProxyBadge account={acc} ctx={proxyBindingContext} onClick={() => setQuickProxyAccount(acc)} />
                        </TableCell>
                        <TableCell className="text-right">
                          <div className="inline-flex items-center justify-end gap-1">
                            <Button
                              variant="ghost"
                              size="icon"
                              className="h-7 w-7"
                              title={t("accounts.vertex.testConnection")}
                              onClick={() => setTestingAccount(acc)}
                            >
                              <Zap className="size-3.5" />
                            </Button>
                            <Button
                              variant="ghost"
                              size="icon"
                              className="h-7 w-7"
                              title={t("accounts.vertex.editConfig")}
                              onClick={() => void openEditModal(acc)}
                            >
                              <Pencil className="size-3.5" />
                            </Button>
                            <Button
                              variant="ghost"
                              size="icon"
                              className="h-7 w-7"
                              title={acc.enabled ? t("accounts.vertex.pauseScheduling") : t("accounts.vertex.resumeScheduling")}
                              onClick={() => void handleToggleEnabled(acc)}
                            >
                              {acc.enabled ? (
                                <PowerOff className="size-3.5 text-amber-600" />
                              ) : (
                                <Power className="size-3.5 text-emerald-600" />
                              )}
                            </Button>
                            <Button
                              variant="ghost"
                              size="icon"
                              className="h-7 w-7 text-muted-foreground hover:text-destructive"
                              title={t("common.delete")}
                              onClick={() => void handleDeleteOne(acc)}
                            >
                              <Trash2 className="size-3.5" />
                            </Button>
                          </div>
                        </TableCell>
                      </TableRow>
                    );
                  })}
                </TableBody>
              </Table>
            </div>
          </StateShell>

          {total > 0 && (
            <Pagination
              page={page}
              totalPages={totalPages}
              totalItems={total}
              pageSize={pageSize}
              pageSizeOptions={DEFAULT_PAGE_SIZE_OPTIONS}
              onPageChange={setPage}
              onPageSizeChange={(size) => {
                setPageSize(size);
                setPage(1);
              }}
            />
          )}
        </CardContent>
      </Card>

      {/* 添加 / 批量导入 */}
      <Modal
        show={showAddModal}
        onClose={() => {
          if (!addSubmitting) setShowAddModal(false);
        }}
        title={
          <span className="inline-flex items-center gap-2.5">
            <span className="inline-flex size-7 shrink-0 items-center justify-center rounded-lg border border-border/80 bg-muted/50 shadow-2xs">
              <ChannelLogo channel="vertex" size={16} />
            </span>
            <span>{t("accounts.vertex.addTitle")}</span>
          </span>
        }
        contentClassName="sm:max-w-[680px]"
        bodyClassName="space-y-4 py-4"
        footer={
          <div className="flex w-full items-center justify-end gap-2">
            <Button variant="outline" size="sm" disabled={addSubmitting} onClick={() => setShowAddModal(false)}>
              {t("common.cancel")}
            </Button>
            {addTab === "single" ? (
              <Button size="sm" disabled={addSubmitting} onClick={() => void handleAddSingle()}>
                {addSubmitting ? <Loader2 className="mr-1.5 size-3.5 animate-spin" /> : null}
                {t("accounts.vertex.saveAndAdd")}
              </Button>
            ) : (
              <Button size="sm" disabled={addSubmitting} onClick={() => void handleBatchImport()}>
                {addSubmitting ? <Loader2 className="mr-1.5 size-3.5 animate-spin" /> : null}
                {t("accounts.vertex.startImport")}
              </Button>
            )}
          </div>
        }
      >
        <SegmentedTabs
          value={addTab}
          onValueChange={(value) => setAddTab(value === "import" ? "import" : "single")}
          tabs={[
            { value: "single", label: t("accounts.vertex.tabSingle") },
            { value: "import", label: t("accounts.vertex.tabImport") },
          ]}
          size="sm"
        />

        {addTab === "single" ? (
          <div className="space-y-4">
            <div className="space-y-1.5">
              <label className="text-xs font-medium text-foreground">{t("accounts.vertex.authKindLabel")}</label>
              <SegmentedTabs
                value={addAuthKind}
                onValueChange={(value) => setAddAuthKind(value === "api_key" ? "api_key" : "service_account")}
                tabs={[
                  { value: "service_account", label: t("accounts.vertex.kindServiceAccount") },
                  { value: "api_key", label: t("accounts.vertex.kindAPIKey") },
                ]}
                size="sm"
              />
            </div>

            {addAuthKind === "service_account" ? (
              <div className="space-y-1.5">
                <div className="flex items-center justify-between gap-2">
                  <label className="text-xs font-medium text-foreground">{t("accounts.vertex.serviceAccountJSON")}</label>
                  <Button variant="outline" size="sm" className="h-7 text-xs" onClick={() => saFileRef.current?.click()}>
                    <Upload className="mr-1 size-3" /> {t("accounts.vertex.chooseFile")}
                  </Button>
                  <input ref={saFileRef} type="file" accept=".json,application/json" className="hidden" onChange={(e) => void handleServiceAccountFile(e)} />
                </div>
                <textarea
                  className={TEXTAREA_CLASS}
                  value={addServiceAccountJSON}
                  onChange={(e) => setAddServiceAccountJSON(e.target.value)}
                  placeholder={t("accounts.vertex.serviceAccountPlaceholder")}
                  spellCheck={false}
                />
                <p className="text-[11px] text-muted-foreground">{t("accounts.vertex.serviceAccountHint")}</p>
              </div>
            ) : (
              <div className="space-y-1.5">
                <label className="text-xs font-medium text-foreground">{t("accounts.vertex.apiKeyLabel")}</label>
                <div className="relative">
                  <Input
                    type={showAddAPIKey ? "text" : "password"}
                    value={addAPIKey}
                    onChange={(e) => setAddAPIKey(e.target.value)}
                    placeholder="AIza..."
                    className="pr-9 font-mono text-xs"
                  />
                  <button
                    type="button"
                    onClick={() => setShowAddAPIKey((prev) => !prev)}
                    className="absolute right-2 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground"
                    aria-label={showAddAPIKey ? t("accounts.vertex.hideKey") : t("accounts.vertex.showKey")}
                  >
                    <KeyRound className="size-3.5" />
                  </button>
                </div>
                <p className="text-[11px] text-muted-foreground">{t("accounts.vertex.apiKeyHint")}</p>
              </div>
            )}

            <div className="grid gap-4 sm:grid-cols-2">
              <div className="space-y-1.5">
                <label className="text-xs font-medium text-foreground">{t("accounts.vertex.nameLabel")}</label>
                <Input value={addName} onChange={(e) => setAddName(e.target.value)} placeholder={t("accounts.vertex.namePlaceholder")} className="text-xs" />
              </div>
              <div className="space-y-1.5">
                <label className="text-xs font-medium text-foreground">{t("accounts.vertex.regionLabel")}</label>
                <Select
                  value={addRegion}
                  onValueChange={setAddRegion}
                  options={regionOptions.map((r) => ({ value: r, label: r }))}
                  compact
                />
              </div>
            </div>

            <ProxyField
              value={addProxyURL}
              onChange={setAddProxyURL}
              proxies={proxies}
              label={t("accounts.proxyUrl")}
            />

            <div className="space-y-1.5">
              <div className="flex items-center justify-between gap-2">
                <label className="text-xs font-medium text-foreground">{t("accounts.vertex.modelsLabel")}</label>
                <Button
                  variant="ghost"
                  size="sm"
                  className="h-7 text-xs"
                  onClick={async () => setAddModelOptions(await loadModelOptions())}
                >
                  <RefreshCw className="mr-1 size-3" /> {t("accounts.vertex.loadModels")}
                </Button>
              </div>
              <ChipInput
                value={addModels}
                onChange={setAddModels}
                options={addModelOptions}
                placeholder={t("accounts.vertex.modelsPlaceholder")}
                emptyMeansAll
              />
              <p className="text-[11px] text-muted-foreground">{t("accounts.vertex.modelsHint")}</p>
            </div>

            <button
              type="button"
              onClick={() => setAddAdvancedOpen((prev) => !prev)}
              className="text-xs font-medium text-primary hover:underline"
            >
              {addAdvancedOpen ? t("accounts.vertex.hideAdvanced") : t("accounts.vertex.showAdvanced")}
            </button>

            {addAdvancedOpen && (
              <div className="space-y-3 rounded-lg border border-border/70 p-3">
                <div className="space-y-1.5">
                  <label className="text-xs font-medium text-foreground">{t("accounts.vertex.baseURLLabel")}</label>
                  <Input
                    value={addBaseURL}
                    onChange={(e) => setAddBaseURL(e.target.value)}
                    placeholder="https://us-central1-aiplatform.googleapis.com"
                    className="font-mono text-xs"
                  />
                </div>
                <div className="space-y-1.5">
                  <label className="text-xs font-medium text-foreground">{t("accounts.vertex.modelMappingLabel")}</label>
                  <Input
                    value={addModelMapping}
                    onChange={(e) => setAddModelMapping(e.target.value)}
                    placeholder="gemini-2.5-pro=my-deployment"
                    className="font-mono text-xs"
                  />
                </div>
                <div className="space-y-1.5">
                  <label className="text-xs font-medium text-foreground">{t("accounts.vertex.customHeadersLabel")}</label>
                  <textarea
                    className={cn(TEXTAREA_CLASS, "min-h-[96px]")}
                    value={addCustomHeadersText}
                    onChange={(e) => setAddCustomHeadersText(e.target.value)}
                    placeholder={'{\n  "X-Custom": "value"\n}'}
                    spellCheck={false}
                  />
                </div>
              </div>
            )}
          </div>
        ) : (
          <div className="space-y-3">
            <div className="flex items-center justify-between gap-2">
              <label className="text-xs font-medium text-foreground">{t("accounts.vertex.importContentLabel")}</label>
              <Button variant="outline" size="sm" className="h-7 text-xs" onClick={() => importFileRef.current?.click()}>
                <FileJson className="mr-1 size-3" /> {t("accounts.vertex.chooseFile")}
              </Button>
              <input ref={importFileRef} type="file" accept=".json,.txt,application/json,text/plain" className="hidden" onChange={(e) => void handleImportFile(e)} />
            </div>
            <textarea
              className={TEXTAREA_CLASS}
              value={importContent}
              onChange={(e) => setImportContent(e.target.value)}
              placeholder={t("accounts.vertex.importPlaceholder")}
              spellCheck={false}
            />
            <p className="text-[11px] text-muted-foreground">{t("accounts.vertex.importHint")}</p>
            <div className="grid gap-4 sm:grid-cols-2">
              <div className="space-y-1.5">
                <label className="text-xs font-medium text-foreground">{t("accounts.vertex.regionLabel")}</label>
                <Select value={importRegion} onValueChange={setImportRegion} options={regionOptions.map((r) => ({ value: r, label: r }))} compact />
              </div>
              <ProxyField value={importProxyURL} onChange={setImportProxyURL} proxies={proxies} label={t("accounts.proxyUrl")} />
            </div>
          </div>
        )}
      </Modal>

      {/* 编辑 */}
      <Modal
        show={Boolean(editingAccount)}
        onClose={() => {
          if (!editSaving) setEditingAccount(null);
        }}
        title={editingAccount ? accountLabel(editingAccount) : ""}
        contentClassName="sm:max-w-[680px]"
        bodyClassName="space-y-4 py-4"
        footer={
          <div className="flex w-full items-center justify-end gap-2">
            <Button variant="outline" size="sm" disabled={editSaving} onClick={() => setEditingAccount(null)}>
              {t("common.cancel")}
            </Button>
            <Button size="sm" disabled={editSaving} onClick={() => void handleSaveEdit()}>
              {editSaving ? <Loader2 className="mr-1.5 size-3.5 animate-spin" /> : null}
              {t("accounts.saveConfig")}
            </Button>
          </div>
        }
      >
        <div className="space-y-4">
          <div className="grid gap-4 sm:grid-cols-2">
            <div className="space-y-1.5">
              <label className="text-xs font-medium text-foreground">{t("accounts.vertex.nameLabel")}</label>
              <Input value={editName} onChange={(e) => setEditName(e.target.value)} className="text-xs" />
            </div>
            <div className="space-y-1.5">
              <label className="text-xs font-medium text-foreground">{t("accounts.vertex.regionLabel")}</label>
              <Select value={editRegion} onValueChange={setEditRegion} options={regionOptions.map((r) => ({ value: r, label: r }))} compact />
            </div>
          </div>

          <div className="space-y-1.5">
            <label className="text-xs font-medium text-foreground">{t("accounts.vertex.serviceAccountJSON")}</label>
            <textarea
              className={cn(TEXTAREA_CLASS, "min-h-[120px]")}
              value={editServiceAccountJSON}
              onChange={(e) => setEditServiceAccountJSON(e.target.value)}
              placeholder={t("accounts.vertex.serviceAccountReplacePlaceholder")}
              spellCheck={false}
            />
            <p className="text-[11px] text-muted-foreground">{t("accounts.vertex.serviceAccountReplaceHint")}</p>
          </div>

          <div className="space-y-1.5">
            <label className="text-xs font-medium text-foreground">{t("accounts.vertex.apiKeyLabel")}</label>
            <div className="relative">
              <Input
                type={showEditAPIKey ? "text" : "password"}
                value={editAPIKey}
                onChange={(e) => setEditAPIKey(e.target.value)}
                placeholder={t("accounts.vertex.apiKeyKeepPlaceholder")}
                className="pr-9 font-mono text-xs"
              />
              <button
                type="button"
                onClick={() => setShowEditAPIKey((prev) => !prev)}
                className="absolute right-2 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground"
                aria-label={showEditAPIKey ? t("accounts.vertex.hideKey") : t("accounts.vertex.showKey")}
              >
                <KeyRound className="size-3.5" />
              </button>
            </div>
          </div>

          <ProxyField value={editProxyURL} onChange={setEditProxyURL} proxies={proxies} label={t("accounts.proxyUrl")} />

          <div className="space-y-1.5">
            <label className="text-xs font-medium text-foreground">{t("accounts.vertex.modelsLabel")}</label>
            <ChipInput value={editModels} onChange={setEditModels} options={editModelOptions} placeholder={t("accounts.vertex.modelsPlaceholder")} emptyMeansAll />
          </div>

          <div className="space-y-1.5">
            <label className="text-xs font-medium text-foreground">{t("accounts.vertex.groupLabel")}</label>
            <AccountGroupMultiSelect
              groups={vertexGroups}
              value={editGroupIDs}
              onChange={setEditGroupIDs}
              placeholder={t("accounts.vertex.groupPlaceholder")}
              emptyLabel={t("accounts.vertex.groupEmpty")}
              selectedLabel={t("accounts.vertex.groupSelected", { count: editGroupIDs.length })}
            />
          </div>

          <div className="space-y-1.5">
            <label className="text-xs font-medium text-foreground">{t("accounts.vertex.allowedKeysLabel")}</label>
            <APIKeyMultiSelect
              options={apiKeys.map((k) => ({ id: k.id, name: k.name }))}
              value={editAllowedKeyIDs}
              disabled={false}
              onChange={setEditAllowedKeyIDs}
              allLabel={t("accounts.vertex.allKeys")}
              selectedLabel={t("accounts.vertex.keysSelected", { count: editAllowedKeyIDs.length })}
              placeholder={t("accounts.vertex.keysPlaceholder")}
              emptyLabel={t("accounts.vertex.noKeys")}
              emptyHint={t("accounts.vertex.noKeysHint")}
            />
          </div>

          <button
            type="button"
            onClick={() => setEditAdvancedOpen((prev) => !prev)}
            className="text-xs font-medium text-primary hover:underline"
          >
            {editAdvancedOpen ? t("accounts.vertex.hideAdvanced") : t("accounts.vertex.showAdvanced")}
          </button>

          {editAdvancedOpen && (
            <div className="space-y-3 rounded-lg border border-border/70 p-3">
              <div className="space-y-1.5">
                <label className="text-xs font-medium text-foreground">{t("accounts.vertex.baseURLLabel")}</label>
                <Input value={editBaseURL} onChange={(e) => setEditBaseURL(e.target.value)} className="font-mono text-xs" />
              </div>
              <div className="space-y-1.5">
                <label className="text-xs font-medium text-foreground">{t("accounts.vertex.modelMappingLabel")}</label>
                <Input value={editModelMapping} onChange={(e) => setEditModelMapping(e.target.value)} className="font-mono text-xs" />
              </div>
              <div className="space-y-1.5">
                <label className="text-xs font-medium text-foreground">{t("accounts.vertex.customHeadersLabel")}</label>
                <textarea
                  className={cn(TEXTAREA_CLASS, "min-h-[96px]")}
                  value={editCustomHeadersText}
                  onChange={(e) => setEditCustomHeadersText(e.target.value)}
                  spellCheck={false}
                />
              </div>
            </div>
          )}
        </div>
      </Modal>

      {testingAccount && (
        <TestConnectionModal account={testingAccount} onClose={() => setTestingAccount(null)} onSettled={() => void loadAccounts()} />
      )}

      <AccountProxyQuickEditor
        account={quickProxyAccount}
        accountLabel={quickProxyAccount ? accountLabel(quickProxyAccount) : ""}
        proxies={proxies}
        ctx={proxyBindingContext}
        onClose={() => setQuickProxyAccount(null)}
        onSaved={() => void loadAccounts()}
      />

      {showGroupManager && (
        <AccountGroupManagerModal
          channel="vertex"
          groups={vertexGroups}
          onClose={() => setShowGroupManager(false)}
          onChanged={() => void loadAux()}
        />
      )}

      {showBatchGroupModal && (
        <BatchAccountGroupModal
          show={showBatchGroupModal}
          ids={Array.from(selectedIds)}
          channel="vertex"
          groups={vertexGroups}
          onClose={() => setShowBatchGroupModal(false)}
          onSaved={() => void loadAccounts()}
          onGroupsChanged={() => void loadAux()}
        />
      )}

      {confirmDialog}
    </div>
  );
}
