import { useState, type FormEvent } from 'react'
import { z } from 'zod'
import { ApiError } from '../../lib/api'
import { useSetUsername } from './useSession'

const usernameSchema = z
  .string()
  .trim()
  .regex(/^[a-zA-Z0-9_]{3,24}$/, 'Use 3-24 letters, numbers, or underscores.')

export function OnboardingPage() {
  const [username, setUsername] = useState('')
  const [validationError, setValidationError] = useState<string | null>(null)
  const mutation = useSetUsername()

  function handleSubmit(e: FormEvent) {
    e.preventDefault()
    const parsed = usernameSchema.safeParse(username)
    if (!parsed.success) {
      setValidationError(parsed.error.issues[0]?.message ?? 'Invalid username')
      return
    }
    setValidationError(null)
    mutation.mutate(parsed.data)
  }

  const serverError =
    mutation.error instanceof ApiError
      ? mutation.error.message
      : mutation.error
        ? 'Failed to save username'
        : null

  return (
    <main className="min-h-screen bg-[#F4F5F9] dark:bg-[#0E101B] text-slate-900 dark:text-slate-100 flex items-center justify-center p-6">
      <form
        onSubmit={handleSubmit}
        className="w-full max-w-sm rounded-3xl border border-slate-100 dark:border-white/10 bg-white dark:bg-[#161829] p-8 space-y-5 shadow-xl shadow-slate-200/50 dark:shadow-none"
      >
        <div className="space-y-1.5">
          <h1 className="text-2xl font-semibold tracking-tight">Choose a username</h1>
          <p className="text-[13.5px] leading-relaxed text-slate-500 dark:text-slate-400">
            Others use this to find and invite you. Your email stays private.
          </p>
        </div>

        <div className="space-y-2">
          <label
            htmlFor="username"
            className="block text-[11px] font-semibold uppercase tracking-wider text-slate-400"
          >
            Username
          </label>
          <input
            id="username"
            type="text"
            value={username}
            onChange={(e) => setUsername(e.target.value)}
            placeholder="e.g. alex_chen"
            autoComplete="username"
            className="w-full rounded-2xl bg-[#F4F5F9] dark:bg-[#1C1F33] px-4 py-2.5 text-sm text-slate-900 dark:text-slate-100 placeholder:text-slate-400 focus:outline-none focus:ring-2 focus:ring-violet-500/40"
          />
          {(validationError || serverError) && (
            <p role="alert" className="text-xs text-rose-500">
              {validationError || serverError}
            </p>
          )}
        </div>

        <button
          type="submit"
          disabled={mutation.isPending}
          className="w-full rounded-full bg-[#7C3AED] px-4 py-2.5 text-sm font-semibold text-white shadow-md shadow-violet-600/25 hover:bg-[#6D28D9] disabled:opacity-50 transition cursor-pointer"
        >
          {mutation.isPending ? 'Saving...' : 'Continue'}
        </button>
      </form>
    </main>
  )
}
