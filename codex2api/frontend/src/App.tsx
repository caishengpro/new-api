import { lazy, Suspense, type ReactNode } from 'react'
import { Navigate, Route, Routes } from 'react-router-dom'
import AuthGate from './components/AuthGate'
import Layout from './components/Layout'
import RouteErrorBoundary from './components/RouteErrorBoundary'
import StateShell from './components/StateShell'
import { ToastProvider } from './components/ToastProvider'
import { BrandingProvider } from './branding'
import { VisibleChannelsProvider } from './visibleChannels'
import { getAdminRole, getTeamPermissions, type TeamPermissionKey } from './api'
import { ThemeProvider } from './hooks/useTheme'
import Dashboard from './pages/Dashboard'

const Accounts = lazy(() => import('./pages/Accounts'))
const Operations = lazy(() => import('./pages/Operations'))
const OperationsErrors = lazy(() => import('./pages/OperationsErrors'))
const RuntimeStatus = lazy(() => import('./pages/RuntimeStatus'))
const Proxies = lazy(() => import('./pages/Proxies'))
const SchedulerBoard = lazy(() => import('./pages/SchedulerBoard'))
const Settings = lazy(() => import('./pages/Settings'))
const Docs = lazy(() => import('./pages/Docs'))
const APIKeys = lazy(() => import('./pages/APIKeys'))
const APIKeyUsagePortal = lazy(() => import('./pages/APIKeyUsagePortal'))
const ImageStudioPortal = lazy(() => import('./pages/ImageStudioPortal'))
const AccountPortal = lazy(() => import('./pages/AccountPortal'))
const Usage = lazy(() => import('./pages/Usage'))
const ImageStudio = lazy(() => import('./pages/ImageStudio'))
const IntelligenceCheck = lazy(() => import('./pages/IntelligenceCheck'))
const QualityTest = lazy(() => import('./pages/QualityTest'))
const PromptFilter = lazy(() => import('./pages/PromptFilter'))
const ThemeSettings = lazy(() => import('./pages/ThemeSettings'))
const ModelPricing = lazy(() => import('./pages/ModelPricing'))
const PayloadRules = lazy(() => import('./pages/PayloadRules'))
const ChannelMonitor = lazy(() => import('./pages/ChannelMonitor'))
const TeamManagement = lazy(() => import('./pages/TeamManagement'))

export default function App() {
  return (
    <ThemeProvider>
      <BrandingProvider>
        <ToastProvider>
          <RouteErrorBoundary>
            <Suspense fallback={<StateShell variant="fullscreen" loading>{null}</StateShell>}>
              <Routes>
                <Route path="/key-usage" element={<Navigate to="/key-usage/overview" replace />} />
                <Route path="/key-usage/:view" element={<APIKeyUsagePortal />} />
                <Route path="/image-studio" element={<Navigate to="/image-studio/studio" replace />} />
                <Route path="/image-studio/:view" element={<ImageStudioPortal />} />
                <Route path="/account-portal" element={<Navigate to="/account-portal/submit" replace />} />
                <Route path="/account-portal/:view" element={<AccountPortal />} />
                <Route path="/*" element={<AdminApp />} />
              </Routes>
            </Suspense>
          </RouteErrorBoundary>
        </ToastProvider>
      </BrandingProvider>
    </ThemeProvider>
  )
}

// 子管理直接输入 URL 时的路由级守卫：没有对应权限位就退回首页，
// 与导航栏的隐藏规则保持一致（fail-closed）。主管理员不受影响。
function TeamRouteGuard({ permission, rootOnly, children }: { permission?: TeamPermissionKey; rootOnly?: boolean; children: ReactNode }) {
  if (getAdminRole() === 'member') {
    if (rootOnly) return <Navigate to="/" replace />
    if (permission && !getTeamPermissions().includes(permission)) return <Navigate to="/" replace />
  }
  return <>{children}</>
}

function AdminApp() {
  return (
    <AuthGate>
      <VisibleChannelsProvider>
      <Layout>
        <Suspense fallback={<StateShell variant="page" loading>{null}</StateShell>}>
          <Routes>
            <Route path="/" element={<Dashboard />} />
            <Route path="/accounts" element={<TeamRouteGuard permission="accounts"><Accounts /></TeamRouteGuard>} />
            <Route path="/accounts/grok" element={<TeamRouteGuard permission="accounts"><Accounts /></TeamRouteGuard>} />
            <Route path="/accounts/antigravity" element={<TeamRouteGuard permission="accounts"><Accounts /></TeamRouteGuard>} />
            <Route path="/accounts/claude" element={<TeamRouteGuard permission="accounts"><Accounts /></TeamRouteGuard>} />
            <Route path="/accounts/kiro" element={<TeamRouteGuard permission="accounts"><Accounts /></TeamRouteGuard>} />
            <Route path="/accounts/opencode" element={<TeamRouteGuard permission="accounts"><Accounts /></TeamRouteGuard>} />
            <Route path="/accounts/vertex" element={<TeamRouteGuard permission="accounts"><Accounts /></TeamRouteGuard>} />
            <Route path="/accounts/bedrock" element={<TeamRouteGuard permission="accounts"><Accounts /></TeamRouteGuard>} />
            <Route path="/accounts/invite" element={<TeamRouteGuard permission="accounts"><Accounts /></TeamRouteGuard>} />
            <Route path="/api-keys" element={<TeamRouteGuard permission="keys"><APIKeys /></TeamRouteGuard>} />
            <Route path="/proxies" element={<TeamRouteGuard permission="proxies"><Proxies /></TeamRouteGuard>} />
            <Route path="/images" element={<Navigate to="/images/studio" replace />} />
            <Route path="/images/:view" element={<TeamRouteGuard rootOnly><ImageStudio /></TeamRouteGuard>} />
            <Route path="/intelligence-check" element={<TeamRouteGuard rootOnly><IntelligenceCheck /></TeamRouteGuard>} />
            <Route path="/quality-test" element={<TeamRouteGuard rootOnly><QualityTest /></TeamRouteGuard>} />
            <Route path="/prompt-filter" element={<Navigate to="/prompt-filter/overview" replace />} />
            <Route path="/prompt-filter/:view" element={<TeamRouteGuard rootOnly><PromptFilter /></TeamRouteGuard>} />
            <Route path="/ops" element={<Navigate to="/ops/overview" replace />} />
            <Route path="/ops/overview" element={<TeamRouteGuard rootOnly><Operations /></TeamRouteGuard>} />
            <Route path="/ops/runtime" element={<TeamRouteGuard rootOnly><RuntimeStatus /></TeamRouteGuard>} />
            <Route path="/ops/errors" element={<TeamRouteGuard rootOnly><OperationsErrors /></TeamRouteGuard>} />
            <Route path="/ops/scheduler" element={<TeamRouteGuard rootOnly><SchedulerBoard /></TeamRouteGuard>} />
            <Route path="/usage" element={<TeamRouteGuard permission="usage"><Usage /></TeamRouteGuard>} />
            <Route path="/channel-monitor" element={<TeamRouteGuard rootOnly><ChannelMonitor /></TeamRouteGuard>} />
            <Route path="/model-pricing" element={<TeamRouteGuard rootOnly><ModelPricing /></TeamRouteGuard>} />
            <Route path="/payload-rules" element={<Navigate to="/payload-rules/editor" replace />} />
            <Route path="/payload-rules/:view" element={<TeamRouteGuard rootOnly><PayloadRules /></TeamRouteGuard>} />
            <Route path="/theme" element={<TeamRouteGuard rootOnly><ThemeSettings /></TeamRouteGuard>} />
            <Route path="/settings" element={<TeamRouteGuard rootOnly><Settings /></TeamRouteGuard>} />
            <Route path="/teams" element={<TeamRouteGuard permission="sub_admins"><TeamManagement /></TeamRouteGuard>} />
            <Route path="/docs" element={<TeamRouteGuard rootOnly><Docs /></TeamRouteGuard>} />
            <Route path="/guide" element={<TeamRouteGuard rootOnly><Navigate to="/docs" replace /></TeamRouteGuard>} />
            <Route path="/api-reference" element={<TeamRouteGuard rootOnly><Navigate to="/docs#model-api" replace /></TeamRouteGuard>} />
          </Routes>
        </Suspense>
      </Layout>
      </VisibleChannelsProvider>
    </AuthGate>
  )
}
