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
  BedrockAuthKind,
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
  "flex min-h-[120px] w-full resize-y rounded-lg border border-input bg-background px-3 py-2.5 font-mono text-xs leading-relaxed text-foreground shadow-2xs transition-colors placeholder:text-muted-foreground/80 focus-visible:border-ring focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50 dark:bg-input/30";

// 常用 Bedrock 区域。模型是否可用取决于账号在该区域的授权。
const REGION_OPTIONS = [
  "us-east-1",
  "us-west-2",
  "ap-northeast-1",
  "ap-southeast-1",
  "eu-central-1",
  "eu-west-1",
  "cn-north-1",
  "cn-northwest-1",
];

const STATUS_OPTIONS = [
  { value: "all", labelKey: "accounts.bedrock.statusAll" },
  { value: "normal", labelKey: "accounts.bedrock.statusNormal" },
  { value: "rate_limited", labelKey: "accounts.bedrock.statusRateLimited" },
  { value: "abnormal", labelKey: "accounts.bedrock.statusAbnormal" },
  { value: "disabled", labelKey: "accounts.bedrock.statusDisabled" },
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

function bedrockAuthKind(account: AccountRow): BedrockAuthKind {
  return account.bedrock_auth_kind === "api_key" ? "api_key" : "access_key";
}

export default function BedrockAccounts({ headerSlot }: { headerSlot?: ReactNode }) {
  const { t } = useTranslation();
  const { showToast } = useToast();
  const { confirm, confirmDialog } = useConfirmDialog();

  const [accounts, setAccounts] = useState<AccountRow[]>([]);
  const [summary, setSummary] = useState<AccountListSummary | null>(null);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(true);
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = usePersistedPageSize("bedrock-accounts", 20, DEFAULT_PAGE_SIZE_OPTIONS);

  const [searchInput, setSearchInput] = useState("");
  const [search, setSearch] = useState("");
  const [statusFilter, setStatusFilter] = useState("all");
  const [kindFilter, setKindFilter] = useState<"all" | BedrockAuthKind>("all");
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
  const [addAuthKind, setAddAuthKind] = useState<BedrockAuthKind>("access_key");
  const [addAccessKeyID, setAddAccessKeyID] = useState("");
  const [addSecretKey, setAddSecretKey] = useState("");
  const [addSessionToken, setAddSessionToken] = useState("");
  const [addAPIKey, setAddAPIKey] = useState("");
  const [showAddSecret, setShowAddSecret] = useState(false);
  const [addRegion, setAddRegion] = useState("us-east-1");
  const [addBaseURL, setAddBaseURL] = useState("");
  const [addProxyURL, setAddProxyURL] = useState("");
  const [addModels, setAddModels] = useState<string[]>([]);
  const [addModelOptions, setAddModelOptions] = useState<string[]>([]);
  const [addModelMapping, setAddModelMapping] = useState("");
  const [addCustomHeadersText, setAddCustomHeadersText] = useState("");
  const [addAdvancedOpen, setAddAdvancedOpen] = useState(false);

  const [importContent, setImportContent] = useState("");
  const [importRegion, setImportRegion] = useState("us-east-1");
  const [importProxyURL, setImportProxyURL] = useState("");
  const importFileRef = useRef<HTMLInputElement | null>(null);

  const [editingAccount, setEditingAccount] = useState<AccountRow | null>(null);
  const [editSaving, setEditSaving] = useState(false);
  const [editName, setEditName] = useState("");
  const [editAccessKeyID, setEditAccessKeyID] = useState("");
  const [editSecretKey, setEditSecretKey] = useState("");
  const [editSessionToken, setEditSessionToken] = useState("");
  const [editAPIKey, setEditAPIKey] = useState("");
  const [showEditSecret, setShowEditSecret] = useState(false);
  const [editRegion, setEditRegion] = useState("us-east-1");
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

  const bedrockGroups = useMemo(() => groups.filter((g) => (g.channel || "codex") === "bedrock"), [groups]);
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
      const params: AccountsPageParams = { channel: "bedrock", page, pageSize };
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
    setGroupFilter((prev) => pruneAccountGroupFilter(prev, bedrockGroups));
  }, [bedrockGroups]);

  const loadModelOptions = useCallback(async (accountId?: number) => {
    try {
      const res = await api.fetchBedrockModels({ account_id: accountId ?? 0 });
      return res.models || [];
    } catch {
      return [];
    }
  }, []);

  const resetAddForm = () => {
    setAddName("");
    setAddAuthKind("access_key");
    setAddAccessKeyID("");
    setAddSecretKey("");
    setAddSessionToken("");
    setAddAPIKey("");
    setShowAddSecret(false);
    setAddRegion("us-east-1");
    setAddBaseURL("");
    setAddProxyURL("");
    setAddModels([]);
    setAddModelOptions([]);
    setAddModelMapping("");
    setAddCustomHeadersText("");
    setAddAdvancedOpen(false);
    setImportContent("");
    setImportRegion("us-east-1");
    setImportProxyURL("");
  };

  const openAddModal = async () => {
    setAddTab("single");
    setShowAddModal(true);
    const models = await loadModelOptions();
    setAddModelOptions(models);
  };

  const handleAddSingle = async () => {
    if (addAuthKind === "access_key" && (!addAccessKeyID.trim() || !addSecretKey.trim())) {
      showToast(t("accounts.bedrock.accessKeyRequired"), "warning");
      return;
    }
    if (addAuthKind === "api_key" && !addAPIKey.trim()) {
      showToast(t("accounts.bedrock.apiKeyRequired"), "warning");
      return;
    }
    setAddSubmitting(true);
    try {
      let headers: Record<string, string> | undefined;
      if (addCustomHeadersText.trim()) {
        headers = JSON.parse(addCustomHeadersText) as Record<string, string>;
      }
      const res = await api.addBedrockAccount({
        name: addName.trim() || undefined,
        auth_kind: addAuthKind,
        access_key_id: addAuthKind === "access_key" ? addAccessKeyID.trim() : undefined,
        secret_access_key: addAuthKind === "access_key" ? addSecretKey.trim() : undefined,
        session_token: addAuthKind === "access_key" ? addSessionToken.trim() || undefined : undefined,
        api_key: addAuthKind === "api_key" ? addAPIKey.trim() : undefined,
        region: addRegion,
        base_url: addBaseURL.trim() || undefined,
        proxy_url: addProxyURL.trim() || undefined,
        models: addModels.length > 0 ? addModels : undefined,
        model_mapping: addModelMapping.trim() || undefined,
        custom_headers: headers,
      });
      showToast(t("accounts.bedrock.addedAccount", { name: res.name }), "success");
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
      showToast(t("accounts.bedrock.importContentRequired"), "warning");
      return;
    }
    setAddSubmitting(true);
    try {
      const res = await api.importBedrockAccounts({
        content: importContent,
        region: importRegion,
        proxy_url: importProxyURL.trim() || undefined,
      });
      showToast(
        t("accounts.bedrock.importDone", { imported: res.imported, duplicates: res.duplicates, failed: res.failed }),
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
    setEditAccessKeyID(account.bedrock_access_key_id || "");
    setEditSecretKey("");
    setEditSessionToken("");
    setEditAPIKey("");
    setShowEditSecret(false);
    setEditRegion(account.bedrock_region || "us-east-1");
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
      await api.updateBedrockAccount(editingAccount.id, {
        name: editName.trim() || undefined,
        access_key_id: editAccessKeyID.trim() || undefined,
        secret_access_key: editSecretKey.trim() || undefined,
        session_token: editSessionToken.trim() || undefined,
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
      showToast(t("accounts.bedrock.savedConfig"), "success");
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
      const payload = await api.exportBedrockAccounts(ids);
      downloadNamedBlob(payload, "bedrock-accounts.json");
      showToast(t("accounts.bedrock.exported"), "success");
    } catch (err) {
      showToast(getErrorMessage(err), "error");
    } finally {
      setExporting(false);
    }
  };

  const handleToggleEnabled = async (account: AccountRow) => {
    try {
      await api.toggleAccountEnabled(account.id, !account.enabled);
      showToast(account.enabled ? t("accounts.bedrock.schedulingPaused") : t("accounts.bedrock.schedulingResumed"), "success");
      void loadAccounts();
    } catch (err) {
      showToast(getErrorMessage(err), "error");
    }
  };

  const handleDeleteOne = async (account: AccountRow) => {
    const ok = await confirm({
      title: t("accounts.bedrock.deleteTitle"),
      description: t("accounts.bedrock.deleteConfirm", { name: accountLabel(account) }),
      confirmText: t("common.delete"),
      confirmVariant: "destructive",
    });
    if (!ok) return;
    try {
      await api.deleteAccount(account.id);
      showToast(t("accounts.bedrock.deleted"), "success");
      void loadAccounts();
    } catch (err) {
      showToast(getErrorMessage(err), "error");
    }
  };

  const handleBatchDelete = async () => {
    const ids = Array.from(selectedIds);
    if (ids.length === 0) return;
    const ok = await confirm({
      title: t("accounts.bedrock.batchDeleteTitle"),
      description: t("accounts.bedrock.batchDeleteConfirm", { count: ids.length }),
      confirmText: t("common.delete"),
      confirmVariant: "destructive",
    });
    if (!ok) return;
    try {
      await api.batchDeleteAccounts(ids);
      showToast(t("accounts.bedrock.batchDeleted", { count: ids.length }), "success");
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
        enabled ? t("accounts.bedrock.batchEnabled", { count: ids.length }) : t("accounts.bedrock.batchPaused", { count: ids.length }),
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

  const accessKeyCount = summary?.bedrock_auth_kinds?.access_key ?? 0;
  const apiKeyCount = summary?.bedrock_auth_kinds?.api_key ?? 0;
  const totalPages = Math.max(1, Math.ceil(total / Math.max(1, pageSize)));
  const regionOptions = useMemo(() => {
    const set = new Set(REGION_OPTIONS);
    for (const acc of accounts) if (acc.bedrock_region) set.add(acc.bedrock_region);
    return Array.from(set);
  }, [accounts]);

  return (
    <div className="space-y-4">
      <PageHeader
        title={t("accounts.bedrock.pageTitle")}
        description={t("accounts.bedrock.pageDesc")}
        titleAdornment={headerSlot}
        hideTitle={Boolean(headerSlot)}
        actionsBelow={Boolean(headerSlot)}
        actions={
          <div className="flex flex-wrap items-center gap-2">
            <Button variant="outline" size="sm" onClick={() => setShowGroupManager(true)}>
              <Sliders className="mr-1.5 size-3.5" /> {t("accounts.bedrock.groupManage")}
            </Button>
            <Button variant="outline" size="sm" disabled={exporting} onClick={() => void handleExport()}>
              <Download className="mr-1.5 size-3.5" /> {t("accounts.export")}
            </Button>
            <Button size="sm" onClick={() => void openAddModal()}>
              <Plus className="mr-1.5 size-3.5" /> {t("accounts.bedrock.addAccount")}
            </Button>
          </div>
        }
      />

      {summary && (
        <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-6">
          <CompactStat label={t("accounts.bedrock.statTotal")} value={summary.total} tone="neutral" />
          <CompactStat label={t("accounts.bedrock.statNormal")} value={summary.normal} tone="success" />
          <CompactStat label={t("accounts.bedrock.statRateLimited")} value={summary.rate_limited} tone="warning" />
          <CompactStat label={t("accounts.bedrock.statAbnormal")} value={summary.abnormal} tone="danger" />
          <CompactStat label={t("accounts.bedrock.statAccessKey")} value={accessKeyCount} tone="neutral" />
          <CompactStat label={t("accounts.bedrock.statAPIKey")} value={apiKeyCount} tone="neutral" />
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
                placeholder={t("accounts.bedrock.searchPlaceholder")}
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
                  value: "access_key",
                  label: t("accounts.bedrock.kindAccessKey"),
                  count: accessKeyCount,
                  dotClassName: "bg-emerald-500",
                },
                { value: "api_key", label: t("accounts.bedrock.kindAPIKey"), count: apiKeyCount, dotClassName: "bg-sky-500" },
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
              groups={bedrockGroups}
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
              <span className="font-medium">{t("accounts.bedrock.selectedCount", { count: selectedIds.size })}</span>
              <div className="flex flex-wrap items-center gap-1.5">
                <Button size="sm" variant="outline" className="h-7 text-xs" onClick={() => void handleBatchEnabled(true)}>
                  <Power className="mr-1 size-3" /> {t("accounts.enable")}
                </Button>
                <Button size="sm" variant="outline" className="h-7 text-xs" onClick={() => void handleBatchEnabled(false)}>
                  <PowerOff className="mr-1 size-3" /> {t("accounts.bedrock.pause")}
                </Button>
                <Button size="sm" variant="outline" className="h-7 text-xs" onClick={() => setShowBatchGroupModal(true)}>
                  <Sliders className="mr-1 size-3" /> {t("accounts.bedrock.assignGroup")}
                </Button>
                <Button size="sm" variant="outline" className="h-7 text-xs" onClick={() => void handleExport(Array.from(selectedIds))}>
                  <Download className="mr-1 size-3" /> {t("accounts.bedrock.exportSelected")}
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
            emptyIcon={<ChannelLogo channel="bedrock" size={28} />}
            emptyTitle={t("accounts.bedrock.emptyTitle")}
            emptyDescription={t("accounts.bedrock.emptyDesc")}
            action={
              <Button size="sm" onClick={() => void openAddModal()}>
                <Plus className="mr-1.5 size-3.5" /> {t("accounts.bedrock.addTitle")}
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
                    <TableHead>{t("accounts.bedrock.colAccount")}</TableHead>
                    <TableHead>{t("accounts.bedrock.colStatus")}</TableHead>
                    <TableHead>{t("accounts.bedrock.colRegion")}</TableHead>
                    <TableHead>{t("accounts.bedrock.colModels")}</TableHead>
                    <TableHead>{t("accounts.bedrock.colProxy")}</TableHead>
                    <TableHead className="text-right">{t("common.actions")}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {accounts.map((acc) => {
                    const kind = bedrockAuthKind(acc);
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
                            <ChannelLogo channel="bedrock" size={16} className="mt-0.5 shrink-0" />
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
                                  {kind === "api_key" ? t("accounts.bedrock.kindAPIKey") : t("accounts.bedrock.kindAccessKey")}
                                </span>
                              </div>
                              <div className="truncate font-mono text-[11px] text-muted-foreground">
                                {acc.bedrock_access_key_id || acc.email || ""}
                              </div>
                            </div>
                          </div>
                        </TableCell>
                        <TableCell>
                          <StatusBadge status={getAccountStatusBadgeStatus(acc)} />
                        </TableCell>
                        <TableCell className="font-mono text-xs">{acc.bedrock_region || "us-east-1"}</TableCell>
                        <TableCell className="text-xs">
                          {acc.models?.length ? t("accounts.bedrock.allowlistCount", { count: acc.models.length }) : t("accounts.bedrock.defaultCatalog")}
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
                              title={t("accounts.bedrock.testConnection")}
                              onClick={() => setTestingAccount(acc)}
                            >
                              <Zap className="size-3.5" />
                            </Button>
                            <Button
                              variant="ghost"
                              size="icon"
                              className="h-7 w-7"
                              title={t("accounts.bedrock.editConfig")}
                              onClick={() => void openEditModal(acc)}
                            >
                              <Pencil className="size-3.5" />
                            </Button>
                            <Button
                              variant="ghost"
                              size="icon"
                              className="h-7 w-7"
                              title={acc.enabled ? t("accounts.bedrock.pauseScheduling") : t("accounts.bedrock.resumeScheduling")}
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
              <ChannelLogo channel="bedrock" size={16} />
            </span>
            <span>{t("accounts.bedrock.addTitle")}</span>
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
                {t("accounts.bedrock.saveAndAdd")}
              </Button>
            ) : (
              <Button size="sm" disabled={addSubmitting} onClick={() => void handleBatchImport()}>
                {addSubmitting ? <Loader2 className="mr-1.5 size-3.5 animate-spin" /> : null}
                {t("accounts.bedrock.startImport")}
              </Button>
            )}
          </div>
        }
      >
        <SegmentedTabs
          value={addTab}
          onValueChange={(value) => setAddTab(value === "import" ? "import" : "single")}
          tabs={[
            { value: "single", label: t("accounts.bedrock.tabSingle") },
            { value: "import", label: t("accounts.bedrock.tabImport") },
          ]}
          size="sm"
        />

        {addTab === "single" ? (
          <div className="space-y-4">
            <div className="space-y-1.5">
              <label className="text-xs font-medium text-foreground">{t("accounts.bedrock.authKindLabel")}</label>
              <SegmentedTabs
                value={addAuthKind}
                onValueChange={(value) => setAddAuthKind(value === "api_key" ? "api_key" : "access_key")}
                tabs={[
                  { value: "access_key", label: t("accounts.bedrock.kindAccessKey") },
                  { value: "api_key", label: t("accounts.bedrock.kindAPIKey") },
                ]}
                size="sm"
              />
            </div>

            {addAuthKind === "access_key" ? (
              <div className="space-y-3">
                <div className="space-y-1.5">
                  <label className="text-xs font-medium text-foreground">{t("accounts.bedrock.accessKeyIDLabel")}</label>
                  <Input
                    value={addAccessKeyID}
                    onChange={(e) => setAddAccessKeyID(e.target.value)}
                    placeholder="AKIA..."
                    className="font-mono text-xs"
                    autoComplete="off"
                  />
                </div>
                <div className="space-y-1.5">
                  <label className="text-xs font-medium text-foreground">{t("accounts.bedrock.secretKeyLabel")}</label>
                  <div className="relative">
                    <Input
                      type={showAddSecret ? "text" : "password"}
                      value={addSecretKey}
                      onChange={(e) => setAddSecretKey(e.target.value)}
                      placeholder="••••••••"
                      className="pr-9 font-mono text-xs"
                      autoComplete="off"
                    />
                    <button
                      type="button"
                      onClick={() => setShowAddSecret((prev) => !prev)}
                      className="absolute right-2 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground"
                      aria-label={showAddSecret ? t("accounts.bedrock.hideKey") : t("accounts.bedrock.showKey")}
                    >
                      <KeyRound className="size-3.5" />
                    </button>
                  </div>
                </div>
                <div className="space-y-1.5">
                  <label className="text-xs font-medium text-foreground">{t("accounts.bedrock.sessionTokenLabel")}</label>
                  <Input
                    value={addSessionToken}
                    onChange={(e) => setAddSessionToken(e.target.value)}
                    placeholder={t("accounts.bedrock.sessionTokenPlaceholder")}
                    className="font-mono text-xs"
                    autoComplete="off"
                  />
                  <p className="text-[11px] text-muted-foreground">{t("accounts.bedrock.sessionTokenHint")}</p>
                </div>
              </div>
            ) : (
              <div className="space-y-1.5">
                <label className="text-xs font-medium text-foreground">{t("accounts.bedrock.apiKeyLabel")}</label>
                <Input
                  value={addAPIKey}
                  onChange={(e) => setAddAPIKey(e.target.value)}
                  placeholder="ABSK..."
                  className="font-mono text-xs"
                  autoComplete="off"
                />
                <p className="text-[11px] text-muted-foreground">{t("accounts.bedrock.apiKeyHint")}</p>
              </div>
            )}

            <div className="grid gap-4 sm:grid-cols-2">
              <div className="space-y-1.5">
                <label className="text-xs font-medium text-foreground">{t("accounts.bedrock.nameLabel")}</label>
                <Input value={addName} onChange={(e) => setAddName(e.target.value)} placeholder={t("accounts.bedrock.namePlaceholder")} className="text-xs" />
              </div>
              <div className="space-y-1.5">
                <label className="text-xs font-medium text-foreground">{t("accounts.bedrock.regionLabel")}</label>
                <Select value={addRegion} onValueChange={setAddRegion} options={regionOptions.map((r) => ({ value: r, label: r }))} compact />
              </div>
            </div>

            <ProxyField value={addProxyURL} onChange={setAddProxyURL} proxies={proxies} label={t("accounts.proxyUrl")} />

            <div className="space-y-1.5">
              <div className="flex items-center justify-between gap-2">
                <label className="text-xs font-medium text-foreground">{t("accounts.bedrock.modelsLabel")}</label>
                <Button variant="ghost" size="sm" className="h-7 text-xs" onClick={async () => setAddModelOptions(await loadModelOptions())}>
                  <RefreshCw className="mr-1 size-3" /> {t("accounts.bedrock.loadModels")}
                </Button>
              </div>
              <ChipInput value={addModels} onChange={setAddModels} options={addModelOptions} placeholder={t("accounts.bedrock.modelsPlaceholder")} emptyMeansAll />
              <p className="text-[11px] text-muted-foreground">{t("accounts.bedrock.modelsHint")}</p>
            </div>

            <button
              type="button"
              onClick={() => setAddAdvancedOpen((prev) => !prev)}
              className="text-xs font-medium text-primary hover:underline"
            >
              {addAdvancedOpen ? t("accounts.bedrock.hideAdvanced") : t("accounts.bedrock.showAdvanced")}
            </button>

            {addAdvancedOpen && (
              <div className="space-y-3 rounded-lg border border-border/70 p-3">
                <div className="space-y-1.5">
                  <label className="text-xs font-medium text-foreground">{t("accounts.bedrock.baseURLLabel")}</label>
                  <Input
                    value={addBaseURL}
                    onChange={(e) => setAddBaseURL(e.target.value)}
                    placeholder="https://bedrock-runtime.us-east-1.amazonaws.com"
                    className="font-mono text-xs"
                  />
                </div>
                <div className="space-y-1.5">
                  <label className="text-xs font-medium text-foreground">{t("accounts.bedrock.modelMappingLabel")}</label>
                  <Input
                    value={addModelMapping}
                    onChange={(e) => setAddModelMapping(e.target.value)}
                    placeholder="claude-sonnet-4-5=anthropic.claude-sonnet-4-5-20250929-v1:0"
                    className="font-mono text-xs"
                  />
                </div>
                <div className="space-y-1.5">
                  <label className="text-xs font-medium text-foreground">{t("accounts.bedrock.customHeadersLabel")}</label>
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
              <label className="text-xs font-medium text-foreground">{t("accounts.bedrock.importContentLabel")}</label>
              <Button variant="outline" size="sm" className="h-7 text-xs" onClick={() => importFileRef.current?.click()}>
                <FileJson className="mr-1 size-3" /> {t("accounts.bedrock.chooseFile")}
              </Button>
              <input ref={importFileRef} type="file" accept=".json,.txt,application/json,text/plain" className="hidden" onChange={(e) => void handleImportFile(e)} />
            </div>
            <textarea
              className={TEXTAREA_CLASS}
              value={importContent}
              onChange={(e) => setImportContent(e.target.value)}
              placeholder={t("accounts.bedrock.importPlaceholder")}
              spellCheck={false}
            />
            <p className="text-[11px] text-muted-foreground">{t("accounts.bedrock.importHint")}</p>
            <div className="grid gap-4 sm:grid-cols-2">
              <div className="space-y-1.5">
                <label className="text-xs font-medium text-foreground">{t("accounts.bedrock.regionLabel")}</label>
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
              <label className="text-xs font-medium text-foreground">{t("accounts.bedrock.nameLabel")}</label>
              <Input value={editName} onChange={(e) => setEditName(e.target.value)} className="text-xs" />
            </div>
            <div className="space-y-1.5">
              <label className="text-xs font-medium text-foreground">{t("accounts.bedrock.regionLabel")}</label>
              <Select value={editRegion} onValueChange={setEditRegion} options={regionOptions.map((r) => ({ value: r, label: r }))} compact />
            </div>
          </div>

          <div className="space-y-1.5">
            <label className="text-xs font-medium text-foreground">{t("accounts.bedrock.accessKeyIDLabel")}</label>
            <Input value={editAccessKeyID} onChange={(e) => setEditAccessKeyID(e.target.value)} className="font-mono text-xs" autoComplete="off" />
          </div>

          <div className="grid gap-4 sm:grid-cols-2">
            <div className="space-y-1.5">
              <label className="text-xs font-medium text-foreground">{t("accounts.bedrock.secretKeyLabel")}</label>
              <div className="relative">
                <Input
                  type={showEditSecret ? "text" : "password"}
                  value={editSecretKey}
                  onChange={(e) => setEditSecretKey(e.target.value)}
                  placeholder={t("accounts.bedrock.keepPlaceholder")}
                  className="pr-9 font-mono text-xs"
                  autoComplete="off"
                />
                <button
                  type="button"
                  onClick={() => setShowEditSecret((prev) => !prev)}
                  className="absolute right-2 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground"
                  aria-label={showEditSecret ? t("accounts.bedrock.hideKey") : t("accounts.bedrock.showKey")}
                >
                  <KeyRound className="size-3.5" />
                </button>
              </div>
            </div>
            <div className="space-y-1.5">
              <label className="text-xs font-medium text-foreground">{t("accounts.bedrock.sessionTokenLabel")}</label>
              <Input
                value={editSessionToken}
                onChange={(e) => setEditSessionToken(e.target.value)}
                placeholder={t("accounts.bedrock.keepPlaceholder")}
                className="font-mono text-xs"
                autoComplete="off"
              />
            </div>
          </div>

          <div className="space-y-1.5">
            <label className="text-xs font-medium text-foreground">{t("accounts.bedrock.apiKeyLabel")}</label>
            <Input
              type="password"
              value={editAPIKey}
              onChange={(e) => setEditAPIKey(e.target.value)}
              placeholder={t("accounts.bedrock.keepPlaceholder")}
              className="font-mono text-xs"
              autoComplete="off"
            />
          </div>

          <ProxyField value={editProxyURL} onChange={setEditProxyURL} proxies={proxies} label={t("accounts.proxyUrl")} />

          <div className="space-y-1.5">
            <label className="text-xs font-medium text-foreground">{t("accounts.bedrock.modelsLabel")}</label>
            <ChipInput value={editModels} onChange={setEditModels} options={editModelOptions} placeholder={t("accounts.bedrock.modelsPlaceholder")} emptyMeansAll />
          </div>

          <div className="space-y-1.5">
            <label className="text-xs font-medium text-foreground">{t("accounts.bedrock.groupLabel")}</label>
            <AccountGroupMultiSelect
              groups={bedrockGroups}
              value={editGroupIDs}
              onChange={setEditGroupIDs}
              placeholder={t("accounts.bedrock.groupPlaceholder")}
              emptyLabel={t("accounts.bedrock.groupEmpty")}
              selectedLabel={t("accounts.bedrock.groupSelected", { count: editGroupIDs.length })}
            />
          </div>

          <div className="space-y-1.5">
            <label className="text-xs font-medium text-foreground">{t("accounts.bedrock.allowedKeysLabel")}</label>
            <APIKeyMultiSelect
              options={apiKeys.map((k) => ({ id: k.id, name: k.name }))}
              value={editAllowedKeyIDs}
              disabled={false}
              onChange={setEditAllowedKeyIDs}
              allLabel={t("accounts.bedrock.allKeys")}
              selectedLabel={t("accounts.bedrock.keysSelected", { count: editAllowedKeyIDs.length })}
              placeholder={t("accounts.bedrock.keysPlaceholder")}
              emptyLabel={t("accounts.bedrock.noKeys")}
              emptyHint={t("accounts.bedrock.noKeysHint")}
            />
          </div>

          <button
            type="button"
            onClick={() => setEditAdvancedOpen((prev) => !prev)}
            className="text-xs font-medium text-primary hover:underline"
          >
            {editAdvancedOpen ? t("accounts.bedrock.hideAdvanced") : t("accounts.bedrock.showAdvanced")}
          </button>

          {editAdvancedOpen && (
            <div className="space-y-3 rounded-lg border border-border/70 p-3">
              <div className="space-y-1.5">
                <label className="text-xs font-medium text-foreground">{t("accounts.bedrock.baseURLLabel")}</label>
                <Input value={editBaseURL} onChange={(e) => setEditBaseURL(e.target.value)} className="font-mono text-xs" />
              </div>
              <div className="space-y-1.5">
                <label className="text-xs font-medium text-foreground">{t("accounts.bedrock.modelMappingLabel")}</label>
                <Input value={editModelMapping} onChange={(e) => setEditModelMapping(e.target.value)} className="font-mono text-xs" />
              </div>
              <div className="space-y-1.5">
                <label className="text-xs font-medium text-foreground">{t("accounts.bedrock.customHeadersLabel")}</label>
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
          channel="bedrock"
          groups={bedrockGroups}
          onClose={() => setShowGroupManager(false)}
          onChanged={() => void loadAux()}
        />
      )}

      {showBatchGroupModal && (
        <BatchAccountGroupModal
          show={showBatchGroupModal}
          ids={Array.from(selectedIds)}
          channel="bedrock"
          groups={bedrockGroups}
          onClose={() => setShowBatchGroupModal(false)}
          onSaved={() => void loadAccounts()}
          onGroupsChanged={() => void loadAux()}
        />
      )}

      {confirmDialog}
    </div>
  );
}
