import { useState, type FormEvent } from 'react'
import { Search, Users, X } from 'lucide-react'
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
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/50 backdrop-blur-xs p-4">
      <form
        onSubmit={handleSubmit}
        className="w-full max-w-md rounded-3xl border border-slate-100 dark:border-white/10 bg-white dark:bg-[#171A2B] p-6 space-y-4 text-slate-900 dark:text-slate-100 shadow-2xl"
      >
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-2.5">
            <div className="flex h-9 w-9 items-center justify-center rounded-2xl bg-violet-50 dark:bg-violet-500/15 text-[#7C3AED] dark:text-violet-300">
              <Users className="h-4 w-4" />
            </div>
            <h3 className="text-[16px] font-semibold tracking-tight">New Group</h3>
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
          value={name}
          onChange={(e) => setName(e.target.value)}
          placeholder="Group name (2-80 chars)"
          required
          minLength={2}
          maxLength={80}
          className="w-full rounded-2xl bg-[#F4F5F9] dark:bg-[#1C1F33] px-4 py-2.5 text-[13.5px] focus:outline-none focus:ring-2 focus:ring-violet-500/40"
        />

        <div className="space-y-2.5">
          <div className="relative">
            <Search className="pointer-events-none absolute left-3.5 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-400" />
            <input
              type="search"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="Add members by username..."
              className="w-full rounded-full bg-[#F4F5F9] dark:bg-[#1C1F33] py-2 pl-9 pr-4 text-[13px] focus:outline-none focus:ring-2 focus:ring-violet-500/40"
            />
          </div>
          {selected.length > 0 && (
            <div className="flex flex-wrap gap-1.5">
              {selected.map((u) => (
                <button
                  key={u.id}
                  type="button"
                  onClick={() => toggleUser(u)}
                  className="inline-flex items-center gap-1 rounded-full bg-violet-50 dark:bg-violet-500/15 px-2.5 py-1 text-xs font-medium text-[#7C3AED] dark:text-violet-300"
                >
                  <span>@{u.username}</span>
                  <X className="h-3 w-3" />
                </button>
              ))}
            </div>
          )}
          {search.trim().length >= 2 && lookup.data && (
            <div className="max-h-36 overflow-y-auto rounded-2xl border border-slate-100 dark:border-white/10 divide-y divide-slate-100 dark:divide-white/[0.06]">
              {lookup.data.users
                .filter((u) => u.id !== currentUserId)
                .map((u) => {
                  const isPicked = selected.some((x) => x.id === u.id)
                  return (
                    <button
                      key={u.id}
                      type="button"
                      onClick={() => toggleUser(u)}
                      className="flex w-full items-center justify-between px-3 py-2 text-xs hover:bg-slate-50 dark:hover:bg-white/[0.04]"
                    >
                      <span>@{u.username}</span>
                      <span className="font-semibold text-[#7C3AED] dark:text-violet-400">
                        {isPicked ? 'Added' : 'Add'}
                      </span>
                    </button>
                  )
                })}
            </div>
          )}
        </div>

        {createGroup.error && (
          <p className="text-xs text-rose-500">
            {createGroup.error instanceof ApiError
              ? createGroup.error.message
              : 'Failed to create group'}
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
            disabled={createGroup.isPending || name.trim().length < 2}
            className="rounded-full bg-[#7C3AED] px-5 py-2 text-xs font-semibold text-white shadow-sm shadow-violet-600/20 hover:bg-[#6D28D9] disabled:opacity-40 transition cursor-pointer"
          >
            {createGroup.isPending ? 'Creating...' : 'Create Group'}
          </button>
        </div>
      </form>
    </div>
  )
}
