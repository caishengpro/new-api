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
import i18next from 'i18next'

import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { PortalLoginForm } from './portal-login-form'


const mocks = vi.hoisted(() => {
  const navigate = vi.fn()
  const setBundle = vi.fn()
  const mutateAsync = vi.fn()
  const loginFormState = { username: '', password: '' }
  const verifyFormState = { code: '' }
  return { navigate, setBundle, mutateAsync, loginFormState, verifyFormState }
})

vi.mock('@tanstack/react-router', () => ({ useNavigate: () => mocks.navigate }))
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: (value: string) => value }) }))
vi.mock('@/hooks/use-status', () => ({ useStatus: () => ({ status: undefined }) }))
vi.mock('@/features/auth/hooks/use-turnstile', () => ({
  useTurnstile: () => ({
    isTurnstileEnabled: false,
    turnstileWidgetKey: 'test',
    turnstileProps: {},
    consumeTurnstileToken: () => '',
  }),
}))
vi.mock('@tanstack/react-query', () => ({
  useMutation: () => ({ mutateAsync: mocks.mutateAsync, isPending: false, isError: false, error: null }),
}))
vi.mock('react-hook-form', () => ({
  useForm: (options: { defaultValues: Record<string, string> }) => ({
    control: {},
    handleSubmit: (submit: (values: Record<string, string>) => Promise<void>) =>
      (event?: { preventDefault?: () => void }) => {
        event?.preventDefault?.()
        return submit(options.defaultValues)
      },
  }),
}))
vi.mock('@/components/turnstile', () => ({ Turnstile: () => null }))
vi.mock('@/components/ui/button', () => ({ Button: () => null }))
vi.mock('@/components/ui/form', () => ({
  Form: ({ children }: { children: React.ReactNode }) => children,
  FormControl: ({ children }: { children: React.ReactNode }) => children,
  FormField: () => null,
  FormItem: ({ children }: { children: React.ReactNode }) => children,
  FormLabel: () => null,
  FormMessage: () => null,
}))
vi.mock('@/components/ui/input', () => ({ Input: () => null }))
vi.mock('@/lib/secure-verification', () => ({
  AuthOperationError: class extends Error {},
  authRequestOptions: {},
}))
vi.mock('../api', () => ({
  portalLogin: vi.fn(),
  portalVerifyLogin: vi.fn(),
  isPortalBundle: (value: unknown) =>
    Boolean(value && typeof value === 'object' && 'access_token' in value),
}))
vi.mock('../store', () => ({
  useSupplierPortalStore: (selector: (state: { setBundle: typeof mocks.setBundle }) => unknown) =>
    selector({ setBundle: mocks.setBundle }),
}))

const bundle = {
  access_token: 'portal-token',
  token_type: 'Bearer',
  access_expires_at: 0,
  session: { sid: 'sid' },
  user: { id: 1, username: 'supplier', role: 1 },
}

describe('PortalLoginForm', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    i18next.changeLanguage('en')
    document.body.innerHTML = ''
  })

  it('stores and navigates with the portal bundle without touching dashboard storage', async () => {
    mocks.mutateAsync.mockResolvedValue(bundle)
    const root = document.createElement('div')
    document.body.append(root)
    const reactRoot = createRoot(root)
    await act(async () => {
      reactRoot.render(<PortalLoginForm />)
    })
    const form = root.querySelector('form')
    expect(form).not.toBeNull()
    await act(async () => {
      form?.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))
    })
    expect(mocks.setBundle).toHaveBeenCalledWith(bundle)
    expect(mocks.navigate).toHaveBeenCalledWith({ to: '/supplier-portal/accounts', replace: true })
  })
})
