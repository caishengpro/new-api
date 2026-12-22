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
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

import { Turnstile } from '@/components/turnstile'
import { Button } from '@/components/ui/button'
import {
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { useTurnstile } from '@/features/auth/hooks/use-turnstile'
import {
  AuthOperationError,
  authRequestOptions,
} from '@/lib/secure-verification'
import { useStatus } from '@/hooks/use-status'

import { isLoginChallenge } from '@/features/auth/secure-verification/api'
import {
  isPortalBundle,
  portalLogin,
  portalVerifyLogin,
  type PortalResponse,
} from '../api'
import { useSupplierPortalStore, type SupplierPortalBundle } from '../store'

const loginSchema = z.object({
  username: z.string().min(1, 'Please enter your username'),
  password: z.string().min(1, 'Please enter your password'),
})

function unwrapPortalResult<T>(response: PortalResponse<T>, fallback: string): T {
  if (!response.success) {
    throw new AuthOperationError(response.message || fallback, response.code)
  }
  return response.data
}

const verifySchema = z.object({
  code: z.string().min(1, 'Please enter the verification code'),
})

export function PortalLoginForm() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const { status } = useStatus()
  const setBundle = useSupplierPortalStore((state) => state.setBundle)
  const [flowToken, setFlowToken] = useState('')
  const {
    isTurnstileEnabled,
    turnstileWidgetKey,
    turnstileProps,
    consumeTurnstileToken,
  } = useTurnstile()
  const passwordEncryptionEnabled =
    (status?.password_login_encryption_enabled ??
      status?.data?.password_login_encryption_enabled ??
      false) === true

  const loginMutation = useMutation({
    mutationFn: async (values: z.infer<typeof loginSchema>) => {
      const turnstile = consumeTurnstileToken()
      if (turnstile === null) throw new AuthOperationError(t('Please wait a moment, human check is initializing...'))
      const response = await portalLogin({
        username: values.username.trim(),
        password: values.password,
        turnstile,
        passwordEncryptionEnabled,
      })
      return unwrapPortalResult(response, t('Login failed'))
    },
    ...authRequestOptions,
    meta: { errorToast: false },
  })
  const verifyMutation = useMutation({
    mutationFn: async (values: z.infer<typeof verifySchema>) =>
      portalVerifyLogin(flowToken, values.code.trim()).then((response) =>
        unwrapPortalResult(response, t('Login failed'))
      ),
    ...authRequestOptions,
    meta: { errorToast: false },
  })

  const loginForm = useForm<z.infer<typeof loginSchema>>({
    resolver: zodResolver(loginSchema),
    defaultValues: { username: '', password: '' },
  })
  const verifyForm = useForm<z.infer<typeof verifySchema>>({
    resolver: zodResolver(verifySchema),
    defaultValues: { code: '' },
  })

  function applyBundle(bundle: SupplierPortalBundle) {
    setBundle(bundle)
    void navigate({ to: '/supplier-portal/accounts', replace: true })
  }

  return (
    <div className='space-y-6'>
      <div className='space-y-1'>
        <h1 className='text-2xl font-semibold'>{t('Supplier Portal')}</h1>
        <p className='text-muted-foreground text-sm'>
          {t('Sign in with your supplier account to manage and review accounts.')}
        </p>
      </div>

      {!flowToken && (
        <Form {...loginForm}>
          <form
            className='space-y-4'
            onSubmit={loginForm.handleSubmit(async (values) => {
              try {
                const data = await loginMutation.mutateAsync(values)
                if (isLoginChallenge(data)) {
                  setFlowToken(data.flow_token)
                  return
                }
                if (!isPortalBundle(data)) {
                  throw new AuthOperationError(t('Login failed'))
                }
                applyBundle(data)
              } catch {
                // The hook surfaces a sanitized error message.
              }
            })}
          >
            <FormField
              control={loginForm.control}
              name='username'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Username')}</FormLabel>
                  <FormControl>
                    <Input
                      {...field}
                      autoComplete='username'
                      disabled={loginMutation.isPending}
                    />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={loginForm.control}
              name='password'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Password')}</FormLabel>
                  <FormControl>
                    <Input
                      {...field}
                      type='password'
                      autoComplete='current-password'
                      disabled={loginMutation.isPending}
                    />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            {isTurnstileEnabled && (
              <Turnstile key={turnstileWidgetKey} {...turnstileProps} />
            )}
            <Button className='w-full' type='submit' disabled={loginMutation.isPending}>
              {t('Sign In')}
            </Button>
          </form>
        </Form>
      )}

      {flowToken && (
        <Form {...verifyForm}>
          <form
            className='space-y-4'
            onSubmit={verifyForm.handleSubmit(async (values) => {
              try {
                const data = await verifyMutation.mutateAsync(values)
                if (!isPortalBundle(data)) {
                  throw new AuthOperationError(t('Login failed'))
                }
                applyBundle(data)
              } catch {
                // The hook surfaces a sanitized error message.
              }
            })}
          >
            <FormField
              control={verifyForm.control}
              name='code'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Verification Code')}</FormLabel>
                  <FormControl>
                    <Input
                      {...field}
                      inputMode='numeric'
                      autoComplete='one-time-code'
                      disabled={verifyMutation.isPending}
                    />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <Button className='w-full' type='submit' disabled={verifyMutation.isPending}>
              {t('Verify and Sign In')}
            </Button>
          </form>
        </Form>
      )}

      {(loginMutation.isError || verifyMutation.isError) && (
        <p role='alert' className='text-destructive text-sm'>
          {AuthOperationError.from(loginMutation.error ?? verifyMutation.error).message}
        </p>
      )}
    </div>
  )
}
