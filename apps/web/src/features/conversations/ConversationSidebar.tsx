import { useState } from 'react'
import { Link2, LogOut, Moon, Plus, Search, Sparkles, Sun, Users } from 'lucide-react'
import { Avatar } from '../../components/Avatar'
import type { Theme } from '../../lib/useTheme'
import type { AuthUser } from '../auth/types'
import { useLogout } from '../auth/useSession'
import { useConversations, useCreateDirectConversation, useLookupUsers } from './api'
import type { ConversationSummary } from './types'

interface SidebarProps {
  user: AuthUser
  selectedId: string | null
  showGlobalIntel?: boolean
  theme?: Theme
  onToggleTheme?: () => void
  onSelect: (id: string) => void
  onOpenGlobalIntel?: () => void
  onOpenNewGroup?: () => void
  onOpenJoinInvite?: () => void
}

export function ConversationSidebar({
  user,
  selectedId,
  showGlobalIntel,
  theme = 'light',
  onToggleTheme,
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
    return c.peer_display_name || (c.peer_username ? `@${c.peer_username}` : 'Direct Message')
  }

  function getSubline(c: ConversationSummary) {
    const parts: string[] = []
    if (c.category_name) parts.push(c.category_name)
    parts.push(c.ai_enabled ? 'AI On' : 'AI Off')
    return parts.join(' · ')
  }

  const allConversations = conversations.data?.conversations ?? []
  const directChats = allConversations.filter((c) => c.type === 'direct')
  const groupChats = allConversations.filter((c) => c.type === 'group')

  function renderRow(c: ConversationSummary) {
    const title = getTitle(c)
    const isActive = selectedId === c.id

    return (
      <button
        key={c.id}
        type="button"
        onClick={() => onSelect(c.id)}
        className={`group relative flex w-full items-center gap-3 rounded-2xl px-3 py-2.5 text-left transition cursor-pointer ${
          isActive
            ? 'bg-[#E6F8FC] dark:bg-violet-500/15'
            : 'hover:bg-slate-50 dark:hover:bg-white/[0.04]'
        }`}
      >
        {isActive && (
          <span className="absolute left-0 top-2.5 bottom-2.5 w-1 rounded-r-full bg-cyan-500 dark:bg-violet-400" />
        )}
        <Avatar
          name={title}
          src={c.type === 'direct' ? c.peer_avatar_url : c.avatar_url}
          size="md"
          online={c.ai_enabled}
        />
        <div className="min-w-0 flex-1">
          <div className="flex items-center justify-between gap-2">
            <p className="truncate text-[13.5px] font-semibold tracking-[-0.01em] text-slate-900 dark:text-slate-100">
              {title}
            </p>
            {c.unread_count > 0 && (
              <span className="inline-flex h-5 min-w-5 shrink-0 items-center justify-center rounded-full bg-rose-500 px-1.5 text-[10.5px] font-semibold text-white">
                {c.unread_count}
              </span>
            )}
          </div>
          <p className="mt-0.5 truncate text-[11.5px] text-slate-500 dark:text-slate-400">
            {getSubline(c)}
          </p>
        </div>
      </button>
    )
  }

  return (
    <aside className="flex h-full w-full flex-col bg-white dark:bg-[#131524] text-slate-900 dark:text-slate-100">
      {/* Mobile Header (desktop shows ProfileRail) */}
      <div className="flex md:hidden items-center justify-between gap-2 border-b border-slate-100 dark:border-white/[0.07] px-4 py-3">
        <div className="flex items-center gap-2.5 min-w-0">
          <Avatar name={user.display_name || user.username} src={user.avatar_url} size="sm" />
          <p className="truncate text-sm font-semibold">{user.display_name || user.username}</p>
        </div>
        <div className="flex items-center gap-1.5">
          {onToggleTheme && (
            <button
              type="button"
              onClick={onToggleTheme}
              aria-label="Toggle dark mode"
              className="rounded-xl border border-slate-200 dark:border-white/10 p-1.5 text-slate-600 dark:text-slate-300"
            >
              {theme === 'dark' ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
            </button>
          )}
          <button
            type="button"
            onClick={() => logout.mutate()}
            disabled={logout.isPending}
            aria-label="Sign out"
            className="rounded-xl border border-slate-200 dark:border-white/10 p-1.5 text-slate-600 dark:text-slate-300"
          >
            <LogOut className="h-4 w-4" />
          </button>
        </div>
      </div>

      {/* Top Action Strip + Pill Search */}
      <div className="space-y-3 border-b border-slate-100 dark:border-white/[0.07] px-4 py-3.5">
        <div className="flex items-center justify-between gap-2">
          <div className="relative flex-1">
            <Search className="pointer-events-none absolute left-3.5 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-400" />
            <input
              type="search"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="Search people..."
              aria-label="Find user by username"
              className="w-full rounded-full bg-[#F4F5F9] dark:bg-[#1C1F33] py-2 pl-9 pr-3.5 text-[13px] text-slate-900 dark:text-slate-100 placeholder:text-slate-400 focus:outline-none focus:ring-2 focus:ring-violet-500/40"
            />
          </div>
          {onOpenNewGroup && (
            <button
              type="button"
              onClick={onOpenNewGroup}
              title="New Group"
              className="inline-flex shrink-0 items-center gap-1 rounded-full bg-[#F4F5F9] dark:bg-[#1C1F33] px-3 py-2 text-xs font-semibold text-slate-700 dark:text-slate-200 hover:bg-violet-50 hover:text-violet-700 dark:hover:bg-violet-500/20 dark:hover:text-violet-300 transition cursor-pointer"
            >
              <Plus className="h-3.5 w-3.5" />
              <span className="hidden sm:inline">New</span>
            </button>
          )}
        </div>

        {/* Mobile Quick Nav */}
        <div className="flex md:hidden flex-wrap gap-1.5">
          {onOpenGlobalIntel && (
            <button
              type="button"
              onClick={onOpenGlobalIntel}
              className={`inline-flex items-center gap-1.5 rounded-full px-3 py-1.5 text-xs font-medium transition ${
                showGlobalIntel
                  ? 'bg-[#7C3AED] text-white'
                  : 'bg-[#F4F5F9] dark:bg-[#1C1F33] text-slate-700 dark:text-slate-300'
              }`}
            >
              <Sparkles className="h-3.5 w-3.5" />
              <span>Global Intelligence</span>
            </button>
          )}
          {onOpenNewGroup && (
            <button
              type="button"
              onClick={onOpenNewGroup}
              className="inline-flex items-center gap-1 rounded-full bg-[#F4F5F9] dark:bg-[#1C1F33] px-3 py-1.5 text-xs font-medium text-slate-700 dark:text-slate-300"
            >
              <Users className="h-3.5 w-3.5" />
              <span>+ New Group</span>
            </button>
          )}
          {onOpenJoinInvite && (
            <button
              type="button"
              onClick={onOpenJoinInvite}
              className="inline-flex items-center gap-1 rounded-full bg-[#F4F5F9] dark:bg-[#1C1F33] px-3 py-1.5 text-xs font-medium text-slate-700 dark:text-slate-300"
            >
              <Link2 className="h-3.5 w-3.5" />
              <span>Join Invite</span>
            </button>
          )}
        </div>

        {search.trim().length >= 2 && (
          <div className="max-h-44 overflow-y-auto rounded-2xl border border-slate-200 dark:border-white/10 bg-white dark:bg-[#1A1D2F] shadow-sm divide-y divide-slate-100 dark:divide-white/[0.06]">
            {lookup.isLoading && (
              <p className="p-3 text-xs text-slate-400">Searching...</p>
            )}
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
                  className="flex w-full items-center justify-between px-3 py-2.5 text-left text-xs hover:bg-slate-50 dark:hover:bg-white/[0.04] transition"
                >
                  <div className="flex items-center gap-2.5">
                    <Avatar name={u.display_name || u.username} src={u.avatar_url} size="xs" />
                    <span className="font-medium text-slate-800 dark:text-slate-100">
                      @{u.username}
                    </span>
                  </div>
                  <span className="font-semibold text-[#7C3AED] dark:text-violet-400">Message</span>
                </button>
              ))}
            {lookup.data && lookup.data.users.filter((u) => u.id !== user.id).length === 0 && (
              <p className="p-3 text-xs text-slate-400">No users found</p>
            )}
          </div>
        )}
      </div>

      {/* Chats & Groups Sections (matching reference right rail) */}
      <nav aria-label="Conversations" className="flex-1 overflow-y-auto px-3 py-3 space-y-5">
        {conversations.isLoading && (
          <p className="px-2 text-xs text-slate-400">Loading chats...</p>
        )}

        {directChats.length > 0 && (
          <section className="space-y-1">
            <h2 className="px-2 pb-1 text-[14px] font-semibold tracking-tight text-slate-900 dark:text-white">
              Chats
            </h2>
            <div className="space-y-0.5">{directChats.map(renderRow)}</div>
          </section>
        )}

        {groupChats.length > 0 && (
          <section className="space-y-1">
            <h2 className="px-2 pb-1 text-[14px] font-semibold tracking-tight text-slate-900 dark:text-white">
              Group
            </h2>
            <div className="space-y-0.5">{groupChats.map(renderRow)}</div>
          </section>
        )}

        {!conversations.isLoading && allConversations.length === 0 && (
          <p className="px-2 py-4 text-xs leading-relaxed text-slate-400">
            No conversations yet. Search a username above to start chatting.
          </p>
        )}
      </nav>
    </aside>
  )
}
