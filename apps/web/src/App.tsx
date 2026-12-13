import { LoginPage } from './features/auth/LoginPage'
import { OnboardingPage } from './features/auth/OnboardingPage'
import { useSession } from './features/auth/useSession'
import { WorkspaceShell } from './features/conversations/WorkspaceShell'

export default function App() {
  const { data, isLoading } = useSession()

  if (isLoading) {
    return (
      <main className="min-h-screen bg-[#F4F5F9] dark:bg-[#0E101B] text-slate-500 dark:text-slate-400 flex items-center justify-center p-6">
        <p className="text-sm font-medium">Loading session...</p>
      </main>
    )
  }

  if (!data?.user) {
    return <LoginPage />
  }

  if (data.user.needs_username) {
    return <OnboardingPage />
  }

  return <WorkspaceShell user={data.user} />
}
