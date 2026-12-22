import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate, useSearch } from '@tanstack/react-router'
/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { Plus } from 'lucide-react'
import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { formatCompactNumber, formatNumber, formatQuota } from '@/lib/format'
import { getLobeIcon } from '@/lib/lobe-icon'

import {
  getSupplierStats,
  listSupplierAccounts,
  listSupplierBatches,
  type SupplierBatch,
  type SupplierPortalAccount,
  type SupplierStatsRange,
} from '../api'

const SUPPLIER_RANGES: SupplierStatsRange[] = ['1h', '6h', '24h', '7d', '30d']

const RANGE_LABELS: Record<SupplierStatsRange, string> = {
  '1h': '1 hour',
  '6h': '6 hours',
  '24h': '24 hours',
  '7d': '7 days',
  '30d': '30 days',
}

const VENDOR_OPTIONS = [
  { key: '', label: 'All', icon: '' },
  { key: 'codex', label: 'Codex', icon: 'Codex.Avatar' },
  { key: 'grok', label: 'Grok', icon: 'Grok.Avatar' },
  { key: 'antigravity', label: 'Antigravity', icon: 'Antigravity.Avatar' },
  { key: 'claude', label: 'Claude', icon: 'Claude.Avatar' },
  { key: 'kiro', label: 'Kiro', icon: 'Kiro.Avatar' },
  { key: 'opencode', label: 'OpenCode', icon: 'OpenCode.Avatar' },
  { key: 'deepseek', label: 'DeepSeek', icon: 'DeepSeek.Color' },
] as const

function accountStatus(account: SupplierPortalAccount) {
  if (account.review_status === 'pending') return 'pending'
  if (account.review_status === 'rejected') return 'rejected'
  return account.status
}

export function PortalOverview() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const search = useSearch({ from: '/supplier-portal/overview' })
  const [range, setRange] = useState<SupplierStatsRange>(
    SUPPLIER_RANGES.includes(search.range as SupplierStatsRange)
      ? (search.range as SupplierStatsRange)
      : '1h'
  )
  const [vendor, setVendor] = useState<string>(
    typeof search.vendor === 'string' ? search.vendor : ''
  )
  const [displayMode, setDisplayMode] = useState<'cards' | 'compact'>('cards')
  const lastSearchRange = useRef<string | undefined>(search.range)
  const lastSearchVendor = useRef<string | undefined>(search.vendor)

  useEffect(() => {
    if (
      lastSearchRange.current !== search.range &&
      SUPPLIER_RANGES.includes(search.range as SupplierStatsRange)
    ) {
      setRange(search.range as SupplierStatsRange)
    }
    lastSearchRange.current = search.range
    if (lastSearchVendor.current !== search.vendor) {
      setVendor(typeof search.vendor === 'string' ? search.vendor : '')
    }
    lastSearchVendor.current = search.vendor
  }, [search.range, search.vendor])

  const handleRangeChange = (next: SupplierStatsRange) => {
    setRange(next)
    navigate({
      to: '/supplier-portal/overview',
      search: {
        range: next,
        vendor: typeof search.vendor === 'string' ? search.vendor : undefined,
      },
      replace: true,
    })
  }

  const handleVendorChange = (next: string) => {
    setVendor(next)
    navigate({
      to: '/supplier-portal/overview',
      search: { range, vendor: next || undefined },
      replace: true,
    })
  }

  const channelRef = useRef<HTMLDivElement>(null)
  const [indicator, setIndicator] = useState<{
    left: number
    width: number
  } | null>(null)
  useLayoutEffect(() => {
    const container = channelRef.current
    if (!container) return
    const measure = () => {
      const active = container.querySelector<HTMLButtonElement>(
        'button[aria-pressed="true"]'
      )
      if (!active) {
        setIndicator(null)
        return
      }
      const next = { left: active.offsetLeft, width: active.offsetWidth }
      setIndicator((prev) =>
        prev && prev.left === next.left && prev.width === next.width
          ? prev
          : next
      )
    }
    measure()
    if (typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(measure)
    observer.observe(container)
    container
      .querySelectorAll('button')
      .forEach((button) => observer.observe(button))
    return () => observer.disconnect()
  }, [vendor])

  useEffect(() => {
    const container = channelRef.current
    const active = container?.querySelector<HTMLButtonElement>(
      'button[aria-pressed="true"]'
    )
    if (!container || !active) return
    const peek = 24
    const start = active.offsetLeft - peek
    const end = active.offsetLeft + active.offsetWidth + peek
    if (start < container.scrollLeft) {
      container.scrollTo({ left: Math.max(0, start), behavior: 'smooth' })
    } else if (end > container.scrollLeft + container.clientWidth) {
      container.scrollTo({
        left: end - container.clientWidth,
        behavior: 'smooth',
      })
    }
  }, [vendor])

  const accountsQuery = useQuery({
    queryKey: ['supplier-portal', 'accounts', vendor],
    queryFn: () =>
      listSupplierAccounts({ limit: 100, ...(vendor ? { vendor } : {}) }),
  })
  const statsQuery = useQuery({
    queryKey: ['supplier-portal', 'stats', range, vendor],
    queryFn: () => getSupplierStats(range, vendor),
    refetchInterval: 60_000,
  })
  const batchesQuery = useQuery({
    queryKey: ['supplier-portal', 'batches'],
    queryFn: listSupplierBatches,
  })

  const accounts: SupplierPortalAccount[] =
    accountsQuery.data?.data?.data?.items ?? []
  const batches: SupplierBatch[] = batchesQuery.data?.data?.data ?? []
  const stats = statsQuery.data?.data?.data as
    | {
        total_accounts: number
        tokens: number
        quota: number
        rpm: number
        tpm: number
        cooldown_accounts: number
        abnormal_accounts: number
        quota_today: number
        quota_yesterday: number
      }
    | undefined

  const active = accounts.filter(
    (account) => accountStatus(account) === 'active'
  ).length
  const pending = accounts.filter(
    (account) => accountStatus(account) === 'pending'
  ).length
  const rejected = accounts.filter(
    (account) => accountStatus(account) === 'rejected'
  ).length
  const cooldown = accounts.filter((account) => {
    const now = statsQuery.dataUpdatedAt
      ? Math.floor(statsQuery.dataUpdatedAt / 1000)
      : 0
    return (
      account.status === 'cooldown' ||
      (account.cooldown_until > 0 && account.cooldown_until > now)
    )
  }).length
  const abnormal = accounts.filter(
    (account) => account.status === 'invalid' || Boolean(account.last_error)
  ).length

  const rangeLabel = t(RANGE_LABELS[range])
  const cards = [
    {
      key: 'tokens',
      label: t('Tokens'),
      value: formatCompactNumber(stats?.tokens ?? 0),
      note: rangeLabel,
    },
    {
      key: 'rpm',
      label: t('Realtime RPM'),
      value: formatNumber(stats?.rpm ?? 0),
      note: t('Requests in the last minute'),
    },
    {
      key: 'tpm',
      label: t('Realtime TPM'),
      value: formatCompactNumber(stats?.tpm ?? 0),
      note: t('Tokens in the last minute'),
    },
    {
      key: 'cooldown',
      label: t('Cooldown'),
      value: formatNumber(stats?.cooldown_accounts ?? cooldown),
      note: t('Accounts cooling down'),
    },
    {
      key: 'abnormal',
      label: t('Abnormal accounts'),
      value: formatNumber(stats?.abnormal_accounts ?? abnormal),
      note: t('Invalid or with recent errors'),
    },
    {
      key: 'volume',
      label: t('Volume'),
      value: formatQuota(stats?.quota ?? stats?.quota_today ?? 0),
      note: rangeLabel,
    },
    {
      key: 'yesterday',
      label: t("Yesterday's volume"),
      value: formatQuota(stats?.quota_yesterday ?? 0),
      note: t('Previous full day'),
    },
  ]

  return (
    <div className='space-y-6'>
      <div className='flex flex-wrap items-start justify-between gap-3'>
        <div>
          <h1 className='text-xl font-semibold'>{t('Overview')}</h1>
          <p className='text-muted-foreground mt-1 text-sm'>
            {t('Supplier account pool status and review queue at a glance')}
          </p>
        </div>
        <Button render={<Link to='/supplier-portal/accounts' />}>
          <Plus aria-hidden='true' />
          {t('Add account')}
        </Button>
      </div>

      <div className='flex flex-wrap items-center gap-3'>
        <div
          ref={channelRef}
          className='border-border bg-muted/40 relative grid max-w-full [scrollbar-width:none] items-center overflow-x-auto overscroll-x-contain rounded-lg border p-0.5 [-ms-overflow-style:none] [&::-webkit-scrollbar]:hidden'
          style={{
            gridTemplateColumns: `repeat(${VENDOR_OPTIONS.length}, minmax(max-content, 1fr))`,
          }}
        >
          {indicator ? (
            <span
              aria-hidden
              className='bg-background pointer-events-none absolute inset-y-0.5 left-0 rounded-md shadow-sm transition-[transform,width] duration-300 ease-out motion-reduce:transition-none'
              style={{
                width: indicator.width,
                transform: `translateX(${indicator.left}px)`,
              }}
            />
          ) : null}
          {VENDOR_OPTIONS.map((option) => (
            <button
              key={option.key || 'all'}
              type='button'
              onClick={() => handleVendorChange(option.key)}
              aria-pressed={vendor === option.key}
              title={t(option.label)}
              className={`relative z-10 inline-flex items-center justify-center gap-1.5 rounded-md px-2.5 py-1.5 text-sm font-semibold whitespace-nowrap transition-colors duration-200 sm:px-3 ${
                vendor === option.key
                  ? 'text-foreground'
                  : 'text-muted-foreground hover:text-foreground opacity-75 hover:opacity-100'
              }`}
            >
              {option.icon ? getLobeIcon(option.icon, 16) : null}
              {t(option.label)}
            </button>
          ))}
        </div>
        <div className='border-border bg-muted/50 inline-flex shrink-0 items-center rounded-lg border p-0.5'>
          {SUPPLIER_RANGES.map((item) => (
            <button
              key={item}
              type='button'
              onClick={() => handleRangeChange(item)}
              aria-pressed={range === item}
              className={`rounded-md px-3 py-1.5 text-sm font-medium whitespace-nowrap transition-colors ${
                range === item
                  ? 'bg-background text-foreground shadow-sm'
                  : 'text-muted-foreground hover:text-foreground'
              }`}
            >
              {t(RANGE_LABELS[item])}
            </button>
          ))}
        </div>
        <div className='border-border bg-muted/50 inline-flex shrink-0 items-center rounded-lg border p-0.5'>
          {(['cards', 'compact'] as const).map((mode) => (
            <button
              key={mode}
              type='button'
              onClick={() => setDisplayMode(mode)}
              aria-pressed={displayMode === mode}
              className={`rounded-md px-3 py-1.5 text-sm font-medium whitespace-nowrap transition-colors ${
                displayMode === mode
                  ? 'bg-background text-foreground shadow-sm'
                  : 'text-muted-foreground hover:text-foreground'
              }`}
            >
              {t(mode === 'cards' ? 'Cards' : 'Compact')}
            </button>
          ))}
        </div>
      </div>

      {displayMode === 'cards' ? (
        <div className='grid gap-4 sm:grid-cols-2 lg:grid-cols-4'>
          <Card size='sm'>
            <CardHeader>
              <CardDescription>{t('Total accounts')}</CardDescription>
              <CardTitle className='text-2xl'>
                {formatNumber(stats?.total_accounts ?? accounts.length)}
              </CardTitle>
            </CardHeader>
            <CardContent className='text-muted-foreground text-xs'>
              {t('Total submitted accounts')}
            </CardContent>
          </Card>
          {cards.map((card) => (
            <Card key={card.key} size='sm'>
              <CardHeader>
                <CardDescription>{card.label}</CardDescription>
                <CardTitle className='text-2xl'>{card.value}</CardTitle>
              </CardHeader>
              <CardContent className='text-muted-foreground text-xs'>
                {card.note}
              </CardContent>
            </Card>
          ))}
        </div>
      ) : (
        <Card size='sm'>
          <CardContent className='divide-y p-0'>
            <div className='flex items-center justify-between px-4 py-3'>
              <span className='text-muted-foreground text-sm'>
                {t('Total accounts')}
              </span>
              <span className='font-medium'>
                {formatNumber(stats?.total_accounts ?? accounts.length)}
              </span>
            </div>
            {cards.map((card) => (
              <div
                key={card.key}
                className='flex items-center justify-between gap-4 px-4 py-3'
              >
                <div className='min-w-0'>
                  <div className='text-sm font-medium'>{card.label}</div>
                  <div className='text-muted-foreground text-xs'>
                    {card.note}
                  </div>
                </div>
                <span className='text-lg font-semibold whitespace-nowrap'>
                  {card.value}
                </span>
              </div>
            ))}
          </CardContent>
        </Card>
      )}

      <Tabs defaultValue='summary'>
        <TabsList>
          <TabsTrigger value='summary'>{t('Summary')}</TabsTrigger>
          <TabsTrigger value='details'>{t('Details')}</TabsTrigger>
        </TabsList>
        <TabsContent value='summary' className='space-y-3'>
          <Card size='sm'>
            <CardHeader>
              <CardTitle>{t('Account status')}</CardTitle>
              <CardDescription>
                {t('Review and runtime status of submitted accounts')}
              </CardDescription>
            </CardHeader>
            <CardContent className='flex flex-wrap gap-2'>
              <Badge variant='secondary'>
                {t('Active')}: {formatNumber(active)}
              </Badge>
              <Badge variant='outline'>
                {t('Pending')}: {formatNumber(pending)}
              </Badge>
              <Badge variant='destructive'>
                {t('Rejected')}: {formatNumber(rejected)}
              </Badge>
              <Badge variant='outline'>
                {t('Import batches')}: {formatNumber(batches.length)}
              </Badge>
            </CardContent>
          </Card>
        </TabsContent>
        <TabsContent value='details'>
          <Card size='sm'>
            <CardHeader>
              <CardTitle>{t('Recent accounts')}</CardTitle>
              <CardDescription>
                {t('Latest account submissions in the pool')}
              </CardDescription>
            </CardHeader>
            <CardContent className='space-y-2'>
              {accounts.slice(0, 10).map((account) => (
                <div
                  key={account.id}
                  className='border-border flex items-center gap-2 border-b py-2 last:border-0'
                >
                  <span className='min-w-0 flex-1 truncate text-sm'>
                    {account.name}
                  </span>
                  <span className='text-muted-foreground text-xs'>
                    {account.vendor}
                  </span>
                  <Badge variant='outline'>{t(accountStatus(account))}</Badge>
                </div>
              ))}
              {accounts.length === 0 && (
                <p className='text-muted-foreground text-sm'>
                  {t('No accounts have been submitted yet')}
                </p>
              )}
            </CardContent>
          </Card>
        </TabsContent>
      </Tabs>
    </div>
  )
}
