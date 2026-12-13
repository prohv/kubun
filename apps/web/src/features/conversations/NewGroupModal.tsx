import { useState, type FormEvent } from 'react'
import { ApiError } from '../../lib/api'
import { useCreateGroupConversation, useLookupUsers } from './api'
import type { PublicUser } from './types'

interface Props {
  currentUserId: string
  onClose: () => void
  onCreated: (conversationId: string) => void
}

export function NewGroupModal({ currentUserId, onClose, onCreated }: Props) {
  const [name, setName] = useState('')
  const [search, setSearch] = useState('')
  const [selected, setSelected] = useState<PublicUser[]>([])
  const lookup = useLookupUsers(search)
  const createGroup = useCreateGroupConversation()

  function toggleUser(u: PublicUser) {
    setSelected((prev) =>
      prev.some((x) => x.id === u.id) ? prev.filter((x) => x.id !== u.id) : [...prev, u],
    )
  }

  function handleSubmit(e: FormEvent) {
    e.preventDefault()
    const trimmed = name.trim()
    if (trimmed.length < 2) return
    createGroup.mutate(
      { name: trimmed, member_ids: selected.map((u) => u.id) },
      {
        onSuccess: (res) => {
          onCreated(res.conversation.id)
          onClose()
        },
      },
    )
  }

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-4">
      <form
        onSubmit={handleSubmit}
        className="w-full max-w-md rounded-lg border border-slate-800 bg-slate-950 p-4 space-y-4 text-slate-100"
      >
        <div className="flex items-center justify-between">
          <h3 className="text-base font-semibold">New Group</h3>
          <button type="button" onClick={onClose} className="text-xs text-slate-400">
            Close
          </button>
        </div>

        <input
          type="text"
          value={name}
          onChange={(e) => setName(e.target.value)}
          placeholder="Group name (2-80 chars)"
          required
          minLength={2}
          maxLength={80}
          className="w-full rounded border border-slate-700 bg-slate-900 px-3 py-2 text-sm"
        />

        <div className="space-y-2">
          <input
            type="search"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder="Add members by username..."
            className="w-full rounded border border-slate-700 bg-slate-900 px-3 py-1.5 text-sm"
          />
          {selected.length > 0 && (
            <div className="flex flex-wrap gap-1">
              {selected.map((u) => (
                <button
                  key={u.id}
                  type="button"
                  onClick={() => toggleUser(u)}
                  className="rounded border border-slate-700 px-2 py-0.5 text-xs"
                >
                  @{u.username} ×
                </button>
              ))}
            </div>
          )}
          {search.trim().length >= 2 && lookup.data && (
            <div className="max-h-36 overflow-y-auto rounded border border-slate-800 divide-y divide-slate-800">
              {lookup.data.users
                .filter((u) => u.id !== currentUserId)
                .map((u) => {
                  const isPicked = selected.some((x) => x.id === u.id)
                  return (
                    <button
                      key={u.id}
                      type="button"
                      onClick={() => toggleUser(u)}
                      className="flex w-full items-center justify-between p-2 text-xs hover:bg-slate-900"
                    >
                      <span>@{u.username}</span>
                      <span>{isPicked ? 'Added' : 'Add'}</span>
                    </button>
                  )
                })}
            </div>
          )}
        </div>

        {createGroup.error && (
          <p className="text-xs text-rose-400">
            {createGroup.error instanceof ApiError
              ? createGroup.error.message
              : 'Failed to create group'}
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
            disabled={createGroup.isPending || name.trim().length < 2}
            className="rounded border border-slate-600 bg-slate-800 px-3 py-1.5 text-xs disabled:opacity-50"
          >
            {createGroup.isPending ? 'Creating...' : 'Create Group'}
          </button>
        </div>
      </form>
    </div>
  )
}
