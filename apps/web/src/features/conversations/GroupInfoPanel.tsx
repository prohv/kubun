import { useState } from 'react'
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
  onClose: () => void
  onLeft: () => void
}

export function GroupInfoPanel({ conversation, currentUserId, onClose, onLeft }: Props) {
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
    <aside className="flex h-full w-full md:w-80 shrink-0 flex-col border-t md:border-t-0 md:border-l border-slate-800 bg-slate-950 p-3 space-y-4 overflow-y-auto text-slate-100">
      <div className="flex items-center justify-between border-b border-slate-800 pb-2">
        <h3 className="text-sm font-semibold">Group Info</h3>
        <button type="button" onClick={onClose} className="text-xs text-slate-400">
          Close
        </button>
      </div>

      {actionError && <p className="text-xs text-rose-400">{actionError}</p>}

      {isAdmin && (
        <div className="space-y-2 border-b border-slate-800 pb-3">
          <p className="text-xs font-medium text-slate-400">Add Member</p>
          <input
            type="search"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder="Search username..."
            className="w-full rounded border border-slate-700 bg-slate-900 px-2.5 py-1.5 text-xs"
          />
          {search.trim().length >= 2 && lookup.data && (
            <div className="max-h-32 overflow-y-auto rounded border border-slate-800 divide-y divide-slate-800">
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
                  className="flex w-full items-center justify-between p-2 text-xs hover:bg-slate-900"
                >
                  <span>@{u.username}</span>
                  <span>Add</span>
                </button>
              ))}
            </div>
          )}
        </div>
      )}

      <div className="space-y-2">
        <p className="text-xs font-medium text-slate-400">
          Members ({members.data?.members.length ?? 0})
        </p>
        <ul className="divide-y divide-slate-800 rounded border border-slate-800">
          {members.data?.members.map((m) => (
            <li key={m.user_id} className="flex items-center justify-between gap-2 p-2 text-xs">
              <div className="min-w-0">
                <p className="truncate font-medium">@{m.username || 'user'}</p>
                <p className="text-slate-400">{m.role}</p>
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
                      className="rounded border border-slate-700 px-1.5 py-0.5"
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
                      className="rounded border border-slate-700 px-1.5 py-0.5 text-rose-400"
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
        <div className="space-y-2 border-t border-slate-800 pt-3">
          <div className="flex items-center justify-between">
            <p className="text-xs font-medium text-slate-400">Invitations</p>
            <button
              type="button"
              onClick={() => {
                setActionError(null)
                createInvite.mutate(undefined, {
                  onSuccess: (res) => setLatestToken(res.invitation.token ?? null),
                  onError: onErr,
                })
              }}
              className="rounded border border-slate-700 px-2 py-1 text-xs"
            >
              + New Link
            </button>
          </div>

          {latestToken && (
            <div className="rounded border border-slate-700 bg-slate-900 p-2 text-xs space-y-1">
              <p className="text-slate-400">Shareable invite link (shown once):</p>
              <p className="break-all select-all">
                {`${window.location.origin}/?invite=${latestToken}`}
              </p>
            </div>
          )}

          <ul className="divide-y divide-slate-800 rounded border border-slate-800">
            {invites.data?.invitations.map((inv) => (
              <li key={inv.id} className="flex items-center justify-between p-2 text-xs">
                <span>
                  Uses: {inv.use_count}
                  {inv.max_uses ? `/${inv.max_uses}` : ''}
                </span>
                <button
                  type="button"
                  onClick={() => revokeInvite.mutate(inv.id, { onError: onErr })}
                  className="rounded border border-slate-700 px-2 py-0.5 text-rose-400"
                >
                  Revoke
                </button>
              </li>
            ))}
            {invites.data?.invitations.length === 0 && (
              <li className="p-2 text-xs text-slate-400">No active invites</li>
            )}
          </ul>
        </div>
      )}

      <div className="pt-2 border-t border-slate-800">
        <button
          type="button"
          onClick={() => {
            setActionError(null)
            leaveGroup.mutate(conversation.id, {
              onSuccess: onLeft,
              onError: onErr,
            })
          }}
          disabled={leaveGroup.isPending}
          className="w-full rounded border border-rose-800 px-3 py-1.5 text-xs text-rose-400"
        >
          {leaveGroup.isPending ? 'Leaving...' : 'Leave Group'}
        </button>
      </div>
    </aside>
  )
}
