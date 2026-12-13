import { LoginPage } from './features/auth/LoginPage'
import { OnboardingPage } from './features/auth/OnboardingPage'
import { useLogout, useSession } from './features/auth/useSession'

export default function App() {
  const { data, isLoading } = useSession()
  const logout = useLogout()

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

  return (
    <main className="min-h-screen bg-slate-950 text-slate-100 flex items-center justify-center p-6">
      <div className="w-full max-w-md rounded-2xl border border-slate-800 bg-slate-900/60 p-8 space-y-4 text-center">
        <h1 className="text-3xl font-semibold tracking-tight">Kubun</h1>
        <p className="text-sm text-slate-300">
          Signed in as <span className="font-medium text-indigo-400">@{data.user.username}</span>
        </p>
        <button
          type="button"
          onClick={() => logout.mutate()}
          disabled={logout.isPending}
          className="rounded-lg border border-slate-700 px-4 py-2 text-sm text-slate-300 hover:bg-slate-800 transition"
        >
          {logout.isPending ? 'Signing out...' : 'Sign out'}
        </button>
      </div>
    </main>
  )
}
