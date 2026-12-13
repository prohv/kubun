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
    <main className="min-h-screen bg-slate-950 text-slate-100 flex items-center justify-center p-6">
      <form
        onSubmit={handleSubmit}
        className="w-full max-w-sm rounded-2xl border border-slate-800 bg-slate-900/60 p-8 space-y-5"
      >
        <div className="space-y-1">
          <h1 className="text-2xl font-semibold tracking-tight">Choose a username</h1>
          <p className="text-sm text-slate-400">
            Others use this to find and invite you. Your email stays private.
          </p>
        </div>

        <div className="space-y-2">
          <label htmlFor="username" className="block text-xs font-medium uppercase tracking-wider text-slate-400">
            Username
          </label>
          <input
            id="username"
            type="text"
            value={username}
            onChange={(e) => setUsername(e.target.value)}
            placeholder="e.g. alex_chen"
            autoComplete="username"
            className="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-slate-100 placeholder:text-slate-500 focus:border-indigo-500 focus:outline-none"
          />
          {(validationError || serverError) && (
            <p role="alert" className="text-xs text-rose-400">
              {validationError || serverError}
            </p>
          )}
        </div>

        <button
          type="submit"
          disabled={mutation.isPending}
          className="w-full rounded-lg bg-indigo-600 px-4 py-2.5 text-sm font-medium text-white hover:bg-indigo-500 disabled:opacity-50 transition"
        >
          {mutation.isPending ? 'Saving...' : 'Continue'}
        </button>
      </form>
    </main>
  )
}
