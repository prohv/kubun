import { useState } from 'react'
import { Copy, Link2, LogOut, Plus, Search, Users } from 'lucide-react'
import { Avatar } from '../../components/Avatar'
import { ApiError } from '../../lib/api'
import {
  useAddGroupMember,
  useConversationMembers,
  useCreateInvitation,
  useInvitations,
  useLeaveGroup,
  useLookupUsers,
  useRemoveGroupMember,
  useRevokeInvitation,
  useUpdateMemberRole,
} from './api'
import type { ConversationSummary } from './types'

interface Props {
  conversation: ConversationSummary
  currentUserId: string
  onClose?: () => void
  onLeft: () => void
}

export function GroupInfoPanel({ conversation, currentUserId, onLeft }: Props) {
  const [search, setSearch] = useState('')
  const [latestToken, setLatestToken] = useState<string | null>(null)
  const [actionError, setActionError] = useState<string | null>(null)

  const isAdmin = conversation.my_role === 'owner' || conversation.my_role === 'admin'
  const isOwner = conversation.my_role === 'owner'

  const members = useConversationMembers(conversation.id)
  const lookup = useLookupUsers(search)
  const addMember = useAddGroupMember(conversation.id)
  const updateRole = useUpdateMemberRole(conversation.id)
  const removeMember = useRemoveGroupMember(conversation.id)
  const leaveGroup = useLeaveGroup()
  const invites = useInvitations(conversation.id, isAdmin)
  const createInvite = useCreateInvitation(conversation.id)
  const revokeInvite = useRevokeInvitation(conversation.id)

  function onErr(err: unknown) {
    setActionError(err instanceof ApiError ? err.message : 'Action failed')
  }

  return (
    <section className="flex flex-1 min-h-0 w-full flex-col overflow-y-auto bg-white dark:bg-[#131524] px-5 md:px-8 py-6 text-slate-900 dark:text-slate-100">
      <div className="mx-auto w-full max-w-2xl space-y-5">
      <div className="flex items-center justify-between border-b border-slate-100 dark:border-white/[0.07] pb-4">
        <div className="flex items-center gap-2.5">
          <div className="flex h-9 w-9 items-center justify-center rounded-2xl bg-violet-50 dark:bg-violet-500/15 text-[#7C3AED] dark:text-violet-300">
            <Users className="h-4 w-4" />
          </div>
          <h3 className="text-[16px] font-semibold tracking-tight">Group Info</h3>
        </div>
      </div>

      {actionError && <p className="text-xs text-rose-500">{actionError}</p>}

      {isAdmin && (
        <div className="space-y-2 border-b border-slate-100 dark:border-white/[0.07] pb-4">
          <p className="text-[11px] font-semibold uppercase tracking-wider text-slate-400">
            Add Member
          </p>
          <div className="relative">
            <Search className="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" />
            <input
              type="search"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="Search username..."
              className="w-full rounded-full bg-[#F4F5F9] dark:bg-[#1C1F33] py-1.5 pl-8 pr-3 text-xs focus:outline-none focus:ring-2 focus:ring-violet-500/40"
            />
          </div>
          {search.trim().length >= 2 && lookup.data && (
            <div className="max-h-36 overflow-y-auto rounded-2xl border border-slate-100 dark:border-white/10 divide-y divide-slate-100 dark:divide-white/[0.06]">
              {lookup.data.users.map((u) => (
                <button
                  key={u.id}
                  type="button"
                  onClick={() => {
                    setActionError(null)
                    addMember.mutate(u.id, {
                      onSuccess: () => setSearch(''),
                      onError: onErr,
                    })
                  }}
                  className="flex w-full items-center justify-between px-3 py-2 text-xs hover:bg-slate-50 dark:hover:bg-white/[0.04]"
                >
                  <span>@{u.username}</span>
                  <span className="font-semibold text-[#7C3AED] dark:text-violet-400">Add</span>
                </button>
              ))}
            </div>
          )}
        </div>
      )}

      <div className="space-y-2.5">
        <p className="text-[11px] font-semibold uppercase tracking-wider text-slate-400">
          Members ({members.data?.members.length ?? 0})
        </p>
        <ul className="space-y-1.5">
          {members.data?.members.map((m) => (
            <li
              key={m.user_id}
              className="flex items-center justify-between gap-2 rounded-2xl bg-[#F8F9FC] dark:bg-[#181B2C] px-3 py-2 text-xs"
            >
              <div className="flex items-center gap-2.5 min-w-0">
                <Avatar name={m.display_name || m.username || 'user'} src={m.avatar_url} size="sm" />
                <div className="min-w-0">
                  <p className="truncate font-semibold text-slate-800 dark:text-slate-100">
                    @{m.username || 'user'}
                  </p>
                  <p className="text-[11px] capitalize text-slate-400">{m.role}</p>
                </div>
              </div>
              {m.user_id !== currentUserId && (
                <div className="flex shrink-0 gap-1">
                  {isOwner && m.role !== 'owner' && (
                    <button
                      type="button"
                      onClick={() => {
                        setActionError(null)
                        updateRole.mutate(
                          { userId: m.user_id, role: m.role === 'admin' ? 'member' : 'admin' },
                          { onError: onErr },
                        )
                      }}
                      className="rounded-full border border-slate-200 dark:border-white/10 px-2 py-0.5 text-[11px] font-medium"
                    >
                      {m.role === 'admin' ? 'Demote' : 'Make Admin'}
                    </button>
                  )}
                  {(isOwner || (isAdmin && m.role === 'member')) && (
                    <button
                      type="button"
                      onClick={() => {
                        setActionError(null)
                        removeMember.mutate(m.user_id, { onError: onErr })
                      }}
                      className="rounded-full border border-rose-200 dark:border-rose-500/30 px-2 py-0.5 text-[11px] font-medium text-rose-500"
                    >
                      Remove
                    </button>
                  )}
                </div>
              )}
            </li>
          ))}
        </ul>
      </div>

      {isAdmin && (
        <div className="space-y-2.5 border-t border-slate-100 dark:border-white/[0.07] pt-4">
          <div className="flex items-center justify-between">
            <p className="flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-wider text-slate-400">
              <Link2 className="h-3.5 w-3.5" />
              <span>Invitations</span>
            </p>
            <button
              type="button"
              onClick={() => {
                setActionError(null)
                createInvite.mutate(undefined, {
                  onSuccess: (res) => setLatestToken(res.invitation.token ?? null),
                  onError: onErr,
                })
              }}
              className="inline-flex items-center gap-1 rounded-full bg-[#7C3AED] px-2.5 py-1 text-[11px] font-semibold text-white"
            >
              <Plus className="h-3 w-3" />
              <span>New Link</span>
            </button>
          </div>

          {latestToken && (
            <div className="rounded-2xl bg-violet-50 dark:bg-violet-500/15 p-3 text-xs space-y-1.5">
              <p className="font-medium text-violet-900 dark:text-violet-200">
                Shareable invite link (shown once):
              </p>
              <div className="flex items-center gap-2">
                <p className="break-all select-all text-[11px] text-slate-700 dark:text-slate-200">
                  {`${window.location.origin}/?invite=${latestToken}`}
                </p>
                <button
                  type="button"
                  aria-label="Copy link"
                  onClick={() =>
                    void navigator.clipboard.writeText(`${window.location.origin}/?invite=${latestToken}`)
                  }
                  className="shrink-0 rounded-lg p-1 text-[#7C3AED]"
                >
                  <Copy className="h-3.5 w-3.5" />
                </button>
              </div>
            </div>
          )}

          {invites.data?.invitations.map((inv) => (
            <div
              key={inv.id}
              className="flex items-center justify-between rounded-2xl bg-[#F8F9FC] dark:bg-[#181B2C] px-3 py-2 text-xs"
            >
              <span>Uses: {inv.use_count}</span>
              <button
                type="button"
                onClick={() => revokeInvite.mutate(inv.id, { onError: onErr })}
                className="font-medium text-rose-500 hover:underline"
              >
                Revoke
              </button>
            </div>
          ))}
        </div>
      )}

      <div className="border-t border-slate-100 dark:border-white/[0.07] pt-4">
        <button
          type="button"
          onClick={() =>
            leaveGroup.mutate(conversation.id, {
              onSuccess: onLeft,
              onError: onErr,
            })
          }
          className="inline-flex w-full items-center justify-center gap-1.5 rounded-full border border-rose-200 dark:border-rose-500/30 px-3 py-2 text-xs font-semibold text-rose-500 hover:bg-rose-50 dark:hover:bg-rose-500/10 transition"
        >
          <LogOut className="h-3.5 w-3.5" />
          <span>Leave Group</span>
        </button>
      </div>
      </div>
    </section>
  )
}
