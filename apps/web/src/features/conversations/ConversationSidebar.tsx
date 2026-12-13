import { useState } from 'react'
import type { AuthUser } from '../auth/types'
import { useLogout } from '../auth/useSession'
import { useConversations, useCreateDirectConversation, useLookupUsers } from './api'
import type { ConversationSummary } from './types'

interface SidebarProps {
  user: AuthUser
  selectedId: string | null
  showGlobalIntel?: boolean
  onSelect: (id: string) => void
  onOpenGlobalIntel?: () => void
  onOpenNewGroup?: () => void
  onOpenJoinInvite?: () => void
}

export function ConversationSidebar({
  user,
  selectedId,
  showGlobalIntel,
  onSelect,
  onOpenGlobalIntel,
  onOpenNewGroup,
  onOpenJoinInvite,
}: SidebarProps) {
  const [search, setSearch] = useState('')
  const conversations = useConversations()
  const lookup = useLookupUsers(search)
  const startDM = useCreateDirectConversation()
  const logout = useLogout()

  function getTitle(c: ConversationSummary) {
    if (c.type === 'group') return c.name || 'Unnamed Group'
    return c.peer_username ? `@${c.peer_username}` : 'Direct Message'
  }

  return (
    <aside className="flex h-full w-full flex-col border-b md:border-b-0 md:border-r border-slate-800 bg-slate-950 text-slate-100">
      <div className="flex items-center justify-between gap-2 border-b border-slate-800 p-3">
        <div className="min-w-0">
          <p className="truncate text-sm font-medium">@{user.username}</p>
        </div>
        <button
          type="button"
          onClick={() => logout.mutate()}
          disabled={logout.isPending}
          className="shrink-0 rounded border border-slate-700 px-2 py-1 text-xs"
        >
          Sign out
        </button>
      </div>

      <div className="flex flex-wrap gap-2 border-b border-slate-800 p-3">
        {onOpenGlobalIntel && (
          <button
            type="button"
            onClick={onOpenGlobalIntel}
            className={`w-full rounded border px-2 py-1.5 text-xs text-left ${
              showGlobalIntel ? 'border-slate-300 font-semibold' : 'border-slate-700'
            }`}
          >
            Global Intelligence
          </button>
        )}
        {onOpenNewGroup && (
          <button
            type="button"
            onClick={onOpenNewGroup}
            className="flex-1 rounded border border-slate-700 px-2 py-1.5 text-xs"
          >
            + New Group
          </button>
        )}
        {onOpenJoinInvite && (
          <button
            type="button"
            onClick={onOpenJoinInvite}
            className="flex-1 rounded border border-slate-700 px-2 py-1.5 text-xs"
          >
            Join Invite
          </button>
        )}
      </div>

      <div className="border-b border-slate-800 p-3 space-y-2">
        <input
          type="search"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
          placeholder="Find user by username..."
          aria-label="Find user by username"
          className="w-full rounded border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-sm"
        />
        {search.trim().length >= 2 && (
          <div className="max-h-40 overflow-y-auto rounded border border-slate-800 divide-y divide-slate-800">
            {lookup.isLoading && <p className="p-2 text-xs text-slate-400">Searching...</p>}
            {lookup.data?.users
              .filter((u) => u.id !== user.id)
              .map((u) => (
                <button
                  key={u.id}
                  type="button"
                  onClick={() => {
                    startDM.mutate(u.id, {
                      onSuccess: (res) => {
                        setSearch('')
                        onSelect(res.conversation.id)
                      },
                    })
                  }}
                  className="flex w-full items-center justify-between p-2 text-left text-xs hover:bg-slate-900"
                >
                  <span>@{u.username}</span>
                  <span className="text-slate-400">Message</span>
                </button>
              ))}
            {lookup.data && lookup.data.users.filter((u) => u.id !== user.id).length === 0 && (
              <p className="p-2 text-xs text-slate-400">No users found</p>
            )}
          </div>
        )}
      </div>

      <nav aria-label="Conversations" className="flex-1 overflow-y-auto divide-y divide-slate-800">
        {conversations.isLoading && <p className="p-3 text-xs text-slate-400">Loading chats...</p>}
        {conversations.data?.conversations.map((c) => (
          <button
            key={c.id}
            type="button"
            onClick={() => onSelect(c.id)}
            className={`flex w-full items-center justify-between gap-2 p-3 text-left ${
              selectedId === c.id ? 'bg-slate-800/80' : 'hover:bg-slate-900'
            }`}
          >
            <div className="min-w-0">
              <p className="truncate text-sm font-medium">{getTitle(c)}</p>
              <p className="text-xs text-slate-400">
                {c.type === 'group' ? 'Group' : 'Direct'} · {c.ai_enabled ? 'AI On' : 'AI Off'}
              </p>
            </div>
            {c.unread_count > 0 && (
              <span className="shrink-0 rounded border border-slate-600 px-1.5 py-0.5 text-xs">
                {c.unread_count}
              </span>
            )}
          </button>
        ))}
        {conversations.data?.conversations.length === 0 && (
          <p className="p-3 text-xs text-slate-400">No conversations yet. Search a username above.</p>
        )}
      </nav>
    </aside>
  )
}
