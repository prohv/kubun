import { useState, type FormEvent } from 'react'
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
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-4">
      <form
        onSubmit={handleSubmit}
        className="w-full max-w-md rounded-lg border border-slate-800 bg-slate-950 p-4 space-y-4 text-slate-100"
      >
        <div className="flex items-center justify-between">
          <h3 className="text-base font-semibold">Join Group via Invite</h3>
          <button type="button" onClick={onClose} className="text-xs text-slate-400">
            Close
          </button>
        </div>

        <input
          type="text"
          value={input}
          onChange={(e) => setInput(e.target.value)}
          placeholder="Paste invite link or token..."
          required
          className="w-full rounded border border-slate-700 bg-slate-900 px-3 py-2 text-sm"
        />

        {join.error && (
          <p className="text-xs text-rose-400">
            {join.error instanceof ApiError ? join.error.message : 'Failed to join group'}
          </p>
        )}

        <div className="flex justify-end gap-2">
          <button
            type="button"
            onClick={onClose}
            className="rounded border border-slate-700 px-3 py-1.5 text-xs"
          >
            Cancel
          </button>
          <button
            type="submit"
            disabled={join.isPending || !input.trim()}
            className="rounded border border-slate-600 bg-slate-800 px-3 py-1.5 text-xs disabled:opacity-50"
          >
            {join.isPending ? 'Joining...' : 'Join Group'}
          </button>
        </div>
      </form>
    </div>
  )
}
