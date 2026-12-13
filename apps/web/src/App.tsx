import { LoginPage } from './features/auth/LoginPage'
import { OnboardingPage } from './features/auth/OnboardingPage'
import { useSession } from './features/auth/useSession'
import { WorkspaceShell } from './features/conversations/WorkspaceShell'

export default function App() {
  const { data, isLoading } = useSession()

  if (isLoading) {
    return (
      <main className="min-h-screen bg-slate-950 text-slate-400 flex items-center justify-center p-6">
        <p className="text-sm">Loading session...</p>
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
