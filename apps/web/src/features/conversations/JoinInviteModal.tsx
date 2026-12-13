import { useState, type FormEvent } from 'react'
import { Link2, X } from 'lucide-react'
import { ApiError } from '../../lib/api'
import { useJoinInvitation } from './api'

interface Props {
  initialToken?: string
  onClose: () => void
  onJoined: (conversationId: string) => void
}

function extractToken(raw: string): string {
  const trimmed = raw.trim()
  try {
    const url = new URL(trimmed)
    return url.searchParams.get('invite') || trimmed
  } catch {
    return trimmed
  }
}

export function JoinInviteModal({ initialToken = '', onClose, onJoined }: Props) {
  const [input, setInput] = useState(initialToken)
  const join = useJoinInvitation()

  function handleSubmit(e: FormEvent) {
    e.preventDefault()
    const token = extractToken(input)
    if (!token) return
    join.mutate(token, {
      onSuccess: (res) => {
        onJoined(res.conversation_id)
        onClose()
      },
    })
  }

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/50 backdrop-blur-xs p-4">
      <form
        onSubmit={handleSubmit}
        className="w-full max-w-md rounded-3xl border border-slate-100 dark:border-white/10 bg-white dark:bg-[#171A2B] p-6 space-y-4 text-slate-900 dark:text-slate-100 shadow-2xl"
      >
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-2.5">
            <div className="flex h-9 w-9 items-center justify-center rounded-2xl bg-violet-50 dark:bg-violet-500/15 text-[#7C3AED] dark:text-violet-300">
              <Link2 className="h-4 w-4" />
            </div>
            <h3 className="text-[16px] font-semibold tracking-tight">Join Group via Invite</h3>
          </div>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close"
            className="rounded-full p-1.5 text-slate-400 hover:bg-slate-100 dark:hover:bg-white/10"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <input
          type="text"
          value={input}
          onChange={(e) => setInput(e.target.value)}
          placeholder="Paste invite link or token..."
          required
          className="w-full rounded-2xl bg-[#F4F5F9] dark:bg-[#1C1F33] px-4 py-2.5 text-[13.5px] focus:outline-none focus:ring-2 focus:ring-violet-500/40"
        />

        {join.error && (
          <p className="text-xs text-rose-500">
            {join.error instanceof ApiError ? join.error.message : 'Failed to join group'}
          </p>
        )}

        <div className="flex justify-end gap-2 pt-1">
          <button
            type="button"
            onClick={onClose}
            className="rounded-full bg-[#F4F5F9] dark:bg-[#1C1F33] px-4 py-2 text-xs font-semibold text-slate-600 dark:text-slate-300"
          >
            Cancel
          </button>
          <button
            type="submit"
            disabled={join.isPending || !input.trim()}
            className="rounded-full bg-[#7C3AED] px-5 py-2 text-xs font-semibold text-white shadow-sm shadow-violet-600/20 hover:bg-[#6D28D9] disabled:opacity-40 transition cursor-pointer"
          >
            {join.isPending ? 'Joining...' : 'Join Group'}
          </button>
        </div>
      </form>
    </div>
  )
}
