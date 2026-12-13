import { API_BASE_URL } from '../../lib/api'

export function LoginPage() {
  return (
    <main className="min-h-screen bg-slate-950 text-slate-100 flex items-center justify-center p-6">
      <div className="w-full max-w-sm rounded-2xl border border-slate-800 bg-slate-900/60 p-8 space-y-6 text-center">
        <div className="space-y-2">
          <h1 className="text-3xl font-semibold tracking-tight">Kubun</h1>
          <p className="text-sm text-slate-400">
            AI-native messaging for focused teams and communities.
          </p>
        </div>

        <a
          href={`${API_BASE_URL}/auth/google`}
          className="inline-flex w-full items-center justify-center rounded-lg bg-white px-4 py-2.5 text-sm font-medium text-slate-950 hover:bg-slate-200 transition"
        >
          Continue with Google
        </a>
      </div>
    </main>
  )
}
