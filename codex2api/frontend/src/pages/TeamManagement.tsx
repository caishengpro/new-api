import { useCallback, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Check, Copy, KeyRound, Plus, RefreshCw, ShieldCheck, Sparkles, Trash2, Users } from 'lucide-react'
import { api, getTeamPermissions, type TeamMemberView, type TeamPermissionKey } from '../api'
import { useToast } from '../hooks/useToast'

interface CreateForm {
  username: string
  display_name: string
  password: string
  permissions: TeamPermissionKey[]
}

interface GeneratedCredential {
  username: string
  password: string
  text: string
  copied: boolean
}

interface EditTarget {
  id: number
  username: string
}

const PERMISSION_KEYS: TeamPermissionKey[] = ['accounts', 'proxies', 'keys', 'usage', 'sub_admins']
const ALL_PERMISSIONS: TeamPermissionKey[] = [...PERMISSION_KEYS]

function randomCredential(): { username: string; password: string } {
  const alphabet = '23456789abcdefghjkmnpqrstuvwxyz'
  const chars = 'abcdefghjkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789!@#$%^&*-_=+'
  const randomBytes = new Uint8Array(48)
  crypto.getRandomValues(randomBytes)
  const username = 'agent_' + Array.from(randomBytes.slice(0, 8), (b) => alphabet[b % alphabet.length]).join('')
  const password = Array.from(randomBytes.slice(8, 40), (b) => chars[b % chars.length]).join('')
  return { username, password }
}

function credentialText(username: string, password: string): string {
  const url = new URL('/admin/', window.location.origin).toString()
  return `管理地址：${url}\n账号：${username}\n密码：${password}`
}

export default function TeamManagement() {
  const { t } = useTranslation()
  const { showToast } = useToast()
  const activePermissions = useMemo(() => getTeamPermissions(), [])
  const grantablePermissions = useMemo(() => activePermissions.filter((key) => key !== 'sub_admins'), [activePermissions])
  const canManageSubAdmins = activePermissions.includes('sub_admins')
  const defaultPermissions = grantablePermissions.length ? grantablePermissions : ALL_PERMISSIONS

  const [members, setMembers] = useState<TeamMemberView[]>([])
  const [loading, setLoading] = useState(true)
  const [submitting, setSubmitting] = useState(false)
  const [form, setForm] = useState<CreateForm>({ username: '', display_name: '', password: '', permissions: defaultPermissions })
  const [generated, setGenerated] = useState<GeneratedCredential | null>(null)
  const [createdCredential, setCreatedCredential] = useState<GeneratedCredential | null>(null)
  const [editTarget, setEditTarget] = useState<EditTarget | null>(null)
  const [editName, setEditName] = useState('')
  const [editPassword, setEditPassword] = useState('')
  const [editPermissions, setEditPermissions] = useState<TeamPermissionKey[]>(defaultPermissions)

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const res = await api.listTeamMembers()
      setMembers(res.members || [])
    } catch (err) {
      showToast(err instanceof Error ? err.message : String(err), 'error')
    } finally {
      setLoading(false)
    }
  }, [showToast])

  useEffect(() => {
    void load()
  }, [load])

  const copyText = async (text: string): Promise<boolean> => {
    try {
      await navigator.clipboard.writeText(text)
      return true
    } catch {
      try {
        const textarea = document.createElement('textarea')
        textarea.value = text
        textarea.style.position = 'fixed'
        textarea.style.opacity = '0'
        document.body.appendChild(textarea)
        textarea.select()
        const ok = document.execCommand('copy')
        textarea.remove()
        return ok
      } catch {
        return false
      }
    }
  }

  const handleGenerate = () => {
    const { username, password } = randomCredential()
    setForm((f) => ({ ...f, username, password, display_name: f.display_name || username }))
    setCreatedCredential(null)
    setGenerated({ username, password, text: credentialText(username, password), copied: false })
    showToast(t('auth.teamCredentialReady'), 'success')
  }

  const copyCredential = async (credential: GeneratedCredential) => {
    const ok = await copyText(credential.text)
    setGenerated((g) => (g && g.text === credential.text ? { ...g, copied: ok } : g))
    setCreatedCredential((g) => (g && g.text === credential.text ? { ...g, copied: ok } : g))
    showToast(t(ok ? 'auth.teamCredentialCopied' : 'auth.teamCopyFailed'), ok ? 'success' : 'error')
  }

  const copyGenerated = async () => {
    if (!generated) return
    if (!createdCredential || createdCredential.text !== generated.text) {
      showToast(t('auth.teamCopyBeforeCreate'), 'error')
      return
    }
    await copyCredential(generated)
  }

  const togglePermission = (key: TeamPermissionKey, current: TeamPermissionKey[], setter: (next: TeamPermissionKey[]) => void) => {
    setter(current.includes(key) ? current.filter((p) => p !== key) : [...current, key])
  }

  const handleCreate = async () => {
    const username = form.username.trim()
    if (!username || !form.password) return
    setSubmitting(true)
    try {
      await api.createTeamMember({
        username,
        display_name: form.display_name.trim(),
        password: form.password,
        permissions: form.permissions,
      })
      const text = credentialText(username, form.password)
      const saved = { username, password: form.password, text, copied: false }
      setForm({ username: '', display_name: '', password: '', permissions: defaultPermissions })
      setGenerated(null)
      setCreatedCredential(saved)
      await load()
      const ok = await copyText(text)
      setCreatedCredential({ ...saved, copied: ok })
      showToast(t(ok ? 'auth.teamCreatedCopy' : 'auth.teamCreatedCopyFailed'), ok ? 'success' : 'error')
    } catch (err) {
      showToast(err instanceof Error ? err.message : String(err), 'error')
    } finally {
      setSubmitting(false)
    }
  }

  const openEdit = (member: TeamMemberView) => {
    setEditTarget({ id: member.id, username: member.username })
    setEditName(member.display_name)
    setEditPassword('')
    setEditPermissions(member.permissions || [])
  }

  const handleSaveEdit = async () => {
    if (!editTarget) return
    const payload: { display_name?: string; password?: string; permissions?: TeamPermissionKey[] } = {
      permissions: editPermissions,
    }
    if (editName.trim()) payload.display_name = editName.trim()
    if (editPassword) payload.password = editPassword
    setSubmitting(true)
    try {
      await api.updateTeamMember(editTarget.id, payload)
      setEditTarget(null)
      setEditPassword('')
      showToast(t('auth.teamUpdated'), 'success')
      await load()
    } catch (err) {
      showToast(err instanceof Error ? err.message : String(err), 'error')
    } finally {
      setSubmitting(false)
    }
  }

  const handleToggle = async (member: TeamMemberView) => {
    setSubmitting(true)
    try {
      await api.updateTeamMember(member.id, { enabled: !member.enabled })
      showToast(t('auth.teamUpdated'), 'success')
      await load()
    } catch (err) {
      showToast(err instanceof Error ? err.message : String(err), 'error')
    } finally {
      setSubmitting(false)
    }
  }

  const handleDelete = async (member: TeamMemberView) => {
    if (!window.confirm(t('auth.teamConfirmDelete'))) return
    setSubmitting(true)
    try {
      await api.deleteTeamMember(member.id)
      showToast(t('auth.teamDeleted'), 'success')
      await load()
    } catch (err) {
      showToast(err instanceof Error ? err.message : String(err), 'error')
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <div className="space-y-5 p-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-3">
          <div className="flex size-10 items-center justify-center rounded-xl bg-primary/10 text-primary ring-1 ring-primary/15">
            <Users className="size-5" />
          </div>
          <div>
            <h1 className="text-xl font-bold text-foreground">{t('auth.teamTitle')}</h1>
            <p className="mt-0.5 text-xs text-muted-foreground">{t('auth.teamSubtitle')}</p>
          </div>
        </div>
        <button
          type="button"
          onClick={() => void load()}
          disabled={loading}
          className="flex h-9 items-center gap-1.5 rounded-lg border border-border bg-background px-3 text-[13px] font-medium text-foreground transition-colors hover:bg-muted/60 disabled:opacity-50"
        >
          <RefreshCw className={`size-3.5 ${loading ? 'animate-spin' : ''}`} />
          {t('common.refresh')}
        </button>
      </div>

      <section className="rounded-2xl border border-border/80 bg-card/90 p-5 shadow-sm">
        <div className="mb-4 flex flex-wrap items-center justify-between gap-2">
          <h2 className="flex items-center gap-2 text-sm font-bold text-foreground">
            <Plus className="size-4 text-primary" />
            {t('auth.teamCreate')}
          </h2>
          <button
            type="button"
            onClick={() => handleGenerate()}
            className="flex h-9 items-center gap-1.5 rounded-lg border border-primary/30 bg-primary/10 px-3 text-[13px] font-semibold text-primary transition-colors hover:bg-primary/20"
          >
            <Sparkles className="size-3.5" />
            {t('auth.teamGenerate')}
          </button>
        </div>
        <div className="grid gap-3 md:grid-cols-3">
          <div>
            <label className="mb-1.5 block text-xs font-semibold text-muted-foreground">{t('auth.teamUsername')}</label>
            <input
              type="text"
              value={form.username}
              onChange={(e) => setForm((f) => ({ ...f, username: e.target.value }))}
              autoComplete="off"
              className="h-10 w-full rounded-md border border-input bg-background px-3 text-sm outline-none focus:border-primary/40 focus:ring-2 focus:ring-primary/10"
            />
          </div>
          <div>
            <label className="mb-1.5 block text-xs font-semibold text-muted-foreground">{t('auth.teamDisplayName')}</label>
            <input
              type="text"
              value={form.display_name}
              onChange={(e) => setForm((f) => ({ ...f, display_name: e.target.value }))}
              className="h-10 w-full rounded-md border border-input bg-background px-3 text-sm outline-none focus:border-primary/40 focus:ring-2 focus:ring-primary/10"
            />
          </div>
          <div>
            <label className="mb-1.5 block text-xs font-semibold text-muted-foreground">{t('auth.teamPassword')}</label>
            <input
              type="text"
              value={form.password}
              onChange={(e) => setForm((f) => ({ ...f, password: e.target.value }))}
              autoComplete="new-password"
              onKeyDown={(e) => { if (e.key === 'Enter') void handleCreate() }}
              className="h-10 w-full rounded-md border border-input bg-background px-3 font-mono text-sm outline-none focus:border-primary/40 focus:ring-2 focus:ring-primary/10"
            />
            <p className="mt-1 text-[11px] text-muted-foreground">{t('auth.teamPasswordHint')}</p>
          </div>
        </div>
        <div className="mt-4">
          <label className="mb-2 block text-xs font-semibold text-muted-foreground">{t('auth.teamPermissions')}</label>
          <div className="flex flex-wrap gap-2">
            {PERMISSION_KEYS.filter((key) => activePermissions.includes(key) && (canManageSubAdmins || key !== 'sub_admins')).map((key) => (
              <button
                key={key}
                type="button"
                onClick={() => togglePermission(key, form.permissions, (next) => setForm((f) => ({ ...f, permissions: next })))}
                className={`flex items-center gap-1.5 rounded-lg border px-2.5 py-1.5 text-xs font-medium transition-colors ${form.permissions.includes(key)
                  ? 'border-primary/40 bg-primary/10 text-primary'
                  : 'border-border bg-background text-muted-foreground hover:bg-muted/60'}`}
              >
                {form.permissions.includes(key) && <Check className="size-3" />}
                {t(`auth.teamPerm.${key}`)}
              </button>
            ))}
          </div>
          <p className="mt-2 text-[11px] text-muted-foreground">{t(canManageSubAdmins ? 'auth.teamPermissionsHint' : 'auth.teamPermissionsScoped')}</p>
        </div>
        {(generated || createdCredential) && (() => {
          const credential = createdCredential || generated!
          const isSaved = credential === createdCredential
          return (
          <div className={`mt-4 rounded-xl border p-3.5 ${isSaved ? 'border-primary/30 bg-primary/5' : 'border-amber-500/40 bg-amber-500/5'}`}>
            <div className="mb-2 flex items-center justify-between gap-2">
              <span className={`text-xs font-semibold ${isSaved ? 'text-primary' : 'text-amber-700 dark:text-amber-400'}`}>
                {t(isSaved ? 'auth.teamCredentialReady' : 'auth.teamCredentialPending')}
              </span>
              <button
                type="button"
                onClick={() => void (isSaved ? copyCredential(credential) : copyGenerated())}
                className={`flex h-7 items-center gap-1 rounded-md border px-2 text-xs font-medium ${isSaved ? 'border-primary/30 text-primary hover:bg-primary/10' : 'border-border text-muted-foreground hover:bg-muted/60'}`}
              >
                {credential.copied && isSaved ? <Check className="size-3" /> : <Copy className="size-3" />}
                {t(credential.copied && isSaved ? 'auth.teamCopied' : 'auth.teamCopyCredential')}
              </button>
            </div>
            <pre className="overflow-x-auto whitespace-pre-wrap font-mono text-xs text-foreground">{credential.text}</pre>
          </div>
          )
        })()}
        <button
          type="button"
          onClick={() => void handleCreate()}
          disabled={submitting || !form.username.trim() || !form.password}
          className="mt-4 flex h-10 items-center justify-center gap-2 rounded-lg bg-primary px-4 text-sm font-semibold text-primary-foreground shadow-sm transition-colors hover:bg-primary/90 disabled:opacity-50"
        >
          <Plus className="size-4" />
          {t('auth.teamCreateSubmit')}
        </button>
      </section>

      <section className="rounded-2xl border border-border/80 bg-card/90 p-5 shadow-sm">
        <div className="overflow-x-auto">
          <table className="w-full min-w-[900px] border-collapse text-left text-sm">
            <thead>
              <tr className="border-b border-border text-xs font-semibold text-muted-foreground">
                <th className="py-2.5 pr-3">{t('auth.teamUsername')}</th>
                <th className="py-2.5 pr-3">{t('auth.teamDisplayName')}</th>
                <th className="py-2.5 pr-3">{t('auth.teamPermissions')}</th>
                <th className="py-2.5 pr-3 text-right">{t('auth.teamAccounts')}</th>
                <th className="py-2.5 pr-3 text-right">{t('auth.teamProxies')}</th>
                <th className="py-2.5 pr-3 text-right">{t('auth.teamKeys')}</th>
                <th className="py-2.5 pr-3 text-right">{t('auth.teamRequests')}</th>
                <th className="py-2.5 pr-3 text-right">{t('auth.teamTokens')}</th>
                <th className="py-2.5 pr-3">{t('auth.teamStatus')}</th>
                <th className="py-2.5 text-right">{t('auth.teamActions')}</th>
              </tr>
            </thead>
            <tbody>
              {members.map((member) => (
                <tr key={member.id} className="border-b border-border/60 last:border-0">
                  <td className="py-3 pr-3 font-mono text-[13px] text-foreground">
                    {member.username}
                    {member.parent_id && <span className="ml-1.5 text-[10px] text-muted-foreground">#{member.parent_id}</span>}
                  </td>
                  <td className="py-3 pr-3 text-muted-foreground">{member.display_name || '—'}</td>
                  <td className="py-3 pr-3">
                    <div className="flex flex-wrap gap-1">
                      {(member.permissions || []).map((key) => (
                        <span key={key} className="rounded-md bg-muted px-1.5 py-0.5 text-[10px] font-medium text-muted-foreground">
                          {t(`auth.teamPerm.${key}`)}
                        </span>
                      ))}
                    </div>
                  </td>
                  <td className="py-3 pr-3 text-right tabular-nums">{member.account_count}</td>
                  <td className="py-3 pr-3 text-right tabular-nums">{member.proxy_count}</td>
                  <td className="py-3 pr-3 text-right tabular-nums">{member.key_count}</td>
                  <td className="py-3 pr-3 text-right tabular-nums">{member.total_requests}</td>
                  <td className="py-3 pr-3 text-right tabular-nums">{member.total_tokens.toLocaleString()}</td>
                  <td className="py-3 pr-3">
                    <span className={`inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-semibold ${member.enabled ? 'bg-emerald-500/10 text-emerald-600 dark:text-emerald-400' : 'bg-muted text-muted-foreground'}`}>
                      <ShieldCheck className="size-3" />
                      {member.enabled ? t('auth.teamEnabled') : t('auth.teamDisabled')}
                    </span>
                  </td>
                  <td className="py-3">
                    <div className="flex items-center justify-end gap-1.5">
                      <button type="button" onClick={() => openEdit(member)} disabled={submitting} className="rounded-md border border-border px-2 py-1 text-xs font-medium text-foreground hover:bg-muted/60 disabled:opacity-50">
                        {t('auth.teamEdit')}
                      </button>
                      <button type="button" onClick={() => void handleToggle(member)} disabled={submitting} className="rounded-md border border-border px-2 py-1 text-xs font-medium text-foreground hover:bg-muted/60 disabled:opacity-50">
                        {t('auth.teamToggleEnabled')}
                      </button>
                      <button type="button" onClick={() => void handleDelete(member)} disabled={submitting} className="flex items-center gap-1 rounded-md border border-red-500/30 px-2 py-1 text-xs font-medium text-red-600 hover:bg-red-500/10 disabled:opacity-50">
                        <Trash2 className="size-3" />
                        {t('auth.teamDelete')}
                      </button>
                    </div>
                  </td>
                </tr>
              ))}
              {!loading && members.length === 0 && (
                <tr>
                  <td colSpan={10} className="py-8 text-center text-sm text-muted-foreground">
                    {t('auth.teamEmpty')}
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </section>

      {editTarget && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/50 p-4" onClick={() => setEditTarget(null)}>
          <div className="w-full max-w-md rounded-2xl border border-border bg-card p-5 shadow-xl" onClick={(e) => e.stopPropagation()}>
            <h2 className="mb-1 flex items-center gap-2 text-base font-bold text-foreground">
              <KeyRound className="size-4 text-primary" />
              {t('auth.teamEdit')} · {editTarget.username}
            </h2>
            <p className="mb-4 text-xs text-muted-foreground">{t('auth.teamPasswordHint')}</p>
            <div className="space-y-3">
              <div>
                <label className="mb-1.5 block text-xs font-semibold text-muted-foreground">{t('auth.teamDisplayName')}</label>
                <input
                  type="text"
                  value={editName}
                  onChange={(e) => setEditName(e.target.value)}
                  className="h-10 w-full rounded-md border border-input bg-background px-3 text-sm outline-none focus:border-primary/40 focus:ring-2 focus:ring-primary/10"
                />
              </div>
              <div>
                <label className="mb-1.5 block text-xs font-semibold text-muted-foreground">{t('auth.teamResetPassword')}</label>
                <input
                  type="password"
                  value={editPassword}
                  onChange={(e) => setEditPassword(e.target.value)}
                  autoComplete="new-password"
                  placeholder="••••••••••••"
                  className="h-10 w-full rounded-md border border-input bg-background px-3 text-sm outline-none focus:border-primary/40 focus:ring-2 focus:ring-primary/10"
                />
              </div>
              <div>
                <label className="mb-2 block text-xs font-semibold text-muted-foreground">{t('auth.teamPermissions')}</label>
                <div className="flex flex-wrap gap-2">
                  {PERMISSION_KEYS.filter((key) => activePermissions.includes(key) && key !== 'sub_admins').map((key) => (
                    <button
                      key={key}
                      type="button"
                      onClick={() => togglePermission(key, editPermissions, setEditPermissions)}
                      className={`flex items-center gap-1.5 rounded-lg border px-2.5 py-1.5 text-xs font-medium transition-colors disabled:opacity-50 ${editPermissions.includes(key)
                        ? 'border-primary/40 bg-primary/10 text-primary'
                        : 'border-border bg-background text-muted-foreground hover:bg-muted/60'}`}
                    >
                      {editPermissions.includes(key) && <Check className="size-3" />}
                      {t(`auth.teamPerm.${key}`)}
                    </button>
                  ))}
                </div>
              </div>
            </div>
            <div className="mt-5 flex justify-end gap-2">
              <button type="button" onClick={() => setEditTarget(null)} className="h-9 rounded-lg border border-border px-4 text-sm font-medium text-foreground hover:bg-muted/60">
                {t('common.cancel')}
              </button>
              <button type="button" onClick={() => void handleSaveEdit()} disabled={submitting} className="h-9 rounded-lg bg-primary px-4 text-sm font-semibold text-primary-foreground hover:bg-primary/90 disabled:opacity-50">
                {t('common.save')}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  )
}
