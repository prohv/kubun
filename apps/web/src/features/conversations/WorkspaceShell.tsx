import { useState } from 'react'
import type { AuthUser } from '../auth/types'
import { useMarkAsRead } from '../messaging/api'
import { MessageTimeline } from '../messaging/MessageTimeline'
import { useRealtimeSync } from '../messaging/useRealtimeSync'
import { useConversations } from './api'
import { ConversationSidebar } from './ConversationSidebar'
import { GroupInfoPanel } from './GroupInfoPanel'
import { JoinInviteModal } from './JoinInviteModal'
import { NewGroupModal } from './NewGroupModal'

function readInitialInviteToken(): string {
  const params = new URLSearchParams(window.location.search)
  return params.get('invite') || ''
}

export function WorkspaceShell({ user }: { user: AuthUser }) {
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const [showGroupInfo, setShowGroupInfo] = useState(false)
  const [showNewGroup, setShowNewGroup] = useState(false)
  const [inviteToken, setInviteToken] = useState<string | null>(() => {
    const token = readInitialInviteToken()
    return token ? token : null
  })

  useRealtimeSync(user.id)
  const conversations = useConversations()
  const markRead = useMarkAsRead(selectedId ?? '')

  const active = conversations.data?.conversations.find((c) => c.id === selectedId) ?? null
  const activeTitle = active
    ? active.type === 'group'
      ? active.name
      : active.peer_username
        ? `@${active.peer_username}`
        : 'Direct Message'
    : null

  function handleSelect(id: string) {
    setSelectedId(id)
    setShowGroupInfo(false)
  }

  return (
    <div className="flex h-screen w-full flex-col md:flex-row bg-slate-950 text-slate-100">
      <div className={`${selectedId ? 'hidden md:flex' : 'flex'} h-full w-full md:w-72 lg:w-80 shrink-0`}>
        <ConversationSidebar
          user={user}
          selectedId={selectedId}
          onSelect={handleSelect}
          onOpenNewGroup={() => setShowNewGroup(true)}
          onOpenJoinInvite={() => setInviteToken('')}
        />
      </div>

      <main className={`${selectedId ? 'flex' : 'hidden md:flex'} flex-1 min-w-0 flex-col`}>
        {active ? (
          <>
            <header className="flex items-center justify-between gap-2 border-b border-slate-800 p-3">
              <div className="flex items-center gap-2 min-w-0">
                <button
                  type="button"
                  onClick={() => {
                    setSelectedId(null)
                    setShowGroupInfo(false)
                  }}
                  className="md:hidden rounded border border-slate-700 px-2 py-1 text-xs"
                >
                  Back
                </button>
                <div className="min-w-0">
                  <h2 className="truncate text-sm font-semibold">{activeTitle}</h2>
                  <p className="text-xs text-slate-400">
                    {active.type} · {active.ai_enabled ? 'AI Enabled' : 'AI Disabled'}
                  </p>
                </div>
              </div>
              <div className="flex shrink-0 items-center gap-2">
                {active.unread_count > 0 && (
                  <button
                    type="button"
                    onClick={() => markRead.mutate(undefined)}
                    disabled={markRead.isPending}
                    className="rounded border border-slate-700 px-2.5 py-1 text-xs"
                  >
                    Mark as Read ({active.unread_count})
                  </button>
                )}
                {active.type === 'group' && (
                  <button
                    type="button"
                    onClick={() => setShowGroupInfo((v) => !v)}
                    className="rounded border border-slate-700 px-2.5 py-1 text-xs"
                  >
                    {showGroupInfo ? 'Hide Info' : 'Group Info'}
                  </button>
                )}
              </div>
            </header>

            <div className="flex flex-1 min-h-0 flex-col md:flex-row">
              <MessageTimeline conversationId={active.id} currentUserId={user.id} />
              {active.type === 'group' && showGroupInfo && (
                <GroupInfoPanel
                  conversation={active}
                  currentUserId={user.id}
                  onClose={() => setShowGroupInfo(false)}
                  onLeft={() => {
                    setShowGroupInfo(false)
                    setSelectedId(null)
                  }}
                />
              )}
            </div>
          </>
        ) : (
          <div className="flex flex-1 items-center justify-center p-6 text-sm text-slate-400">
            Select a conversation or start a new one.
          </div>
        )}
      </main>

      {showNewGroup && (
        <NewGroupModal
          currentUserId={user.id}
          onClose={() => setShowNewGroup(false)}
          onCreated={handleSelect}
        />
      )}

      {inviteToken !== null && (
        <JoinInviteModal
          initialToken={inviteToken}
          onClose={() => setInviteToken(null)}
          onJoined={(id) => {
            window.history.replaceState({}, '', window.location.pathname)
            handleSelect(id)
          }}
        />
      )}
    </div>
  )
}
