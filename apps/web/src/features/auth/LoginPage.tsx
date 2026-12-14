import { Sparkles } from 'lucide-react'
import { API_BASE_URL } from '../../lib/api'

export function LoginPage() {
  return (
    <main className="min-h-screen bg-[#F4F5F9] dark:bg-[#0E101B] text-slate-900 dark:text-slate-100 flex items-center justify-center p-6">
      <div className="w-full max-w-sm rounded-3xl border border-slate-100 dark:border-white/10 bg-white dark:bg-[#161829] p-8 space-y-6 text-center shadow-xl shadow-slate-200/50 dark:shadow-none">
        <div className="mx-auto flex h-12 w-12 items-center justify-center rounded-2xl bg-[#7C3AED] text-white shadow-lg shadow-violet-600/25">
          <Sparkles className="h-6 w-6" />
        </div>
        <div className="space-y-2">
          <h1 className="text-3xl font-semibold tracking-tight">Kubun</h1>
          <p className="text-[13.5px] leading-relaxed text-slate-500 dark:text-slate-400">
            AI-native messaging for focused teams and communities.
          </p>
        </div>

        <a
          href={`${API_BASE_URL}/auth/google`}
          className="inline-flex w-full items-center justify-center rounded-full bg-[#7C3AED] px-5 py-3 text-sm font-semibold text-white shadow-md shadow-violet-600/25 hover:bg-[#6D28D9] transition"
        >
          Continue with Google
        </a>
      </div>
    </main>
  )
}
