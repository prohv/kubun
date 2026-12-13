import { useState } from 'react'
import type { AuthUser } from '../auth/types'
import { ContextualIntelligencePanel } from '../intelligence/ContextualIntelligencePanel'
import { GlobalIntelligenceView } from '../intelligence/GlobalIntelligenceView'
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
  const [showGlobalIntel, setShowGlobalIntel] = useState(true)
  const [showGroupInfo, setShowGroupInfo] = useState(false)
  const [showIntelPanel, setShowIntelPanel] = useState(false)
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
    setShowGlobalIntel(false)
    setShowGroupInfo(false)
  }

  function handleOpenGlobalIntel() {
    setSelectedId(null)
    setShowGroupInfo(false)
    setShowIntelPanel(false)
    setShowGlobalIntel(true)
  }

  return (
    <div className="flex h-screen w-full flex-col md:flex-row bg-slate-950 text-slate-100">
      <div
        className={`${
          selectedId || showGlobalIntel ? 'hidden md:flex' : 'flex'
        } h-full w-full md:w-72 lg:w-80 shrink-0`}
      >
        <ConversationSidebar
          user={user}
          selectedId={selectedId}
          showGlobalIntel={showGlobalIntel && !selectedId}
          onSelect={handleSelect}
          onOpenGlobalIntel={handleOpenGlobalIntel}
          onOpenNewGroup={() => setShowNewGroup(true)}
          onOpenJoinInvite={() => setInviteToken('')}
        />
      </div>

      <main className={`${selectedId || showGlobalIntel ? 'flex' : 'hidden md:flex'} flex-1 min-w-0 flex-col`}>
        {active ? (
          <>
            <header className="flex items-center justify-between gap-2 border-b border-slate-800 p-3">
              <div className="flex items-center gap-2 min-w-0">
                <button
                  type="button"
                  onClick={() => {
                    setSelectedId(null)
                    setShowGroupInfo(false)
                    setShowIntelPanel(false)
                  }}
                  className="md:hidden rounded border border-slate-700 px-2 py-1 text-xs"
                >
                  Back
                </button>
                <div className="min-w-0">
                  <h2 className="truncate text-sm font-semibold">{activeTitle}</h2>
                  <p className="text-xs text-slate-400">
                    {active.type} · {active.ai_enabled ? 'AI Enabled' : 'AI Disabled'}
                    {active.category_name ? ` · ${active.category_name}` : ''}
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
                <button
                  type="button"
                  onClick={() => {
                    setShowIntelPanel((v) => !v)
                    setShowGroupInfo(false)
                  }}
                  className="rounded border border-slate-700 px-2.5 py-1 text-xs"
                >
                  {showIntelPanel ? 'Hide AI' : 'Intelligence'}
                </button>
                {active.type === 'group' && (
                  <button
                    type="button"
                    onClick={() => {
                      setShowGroupInfo((v) => !v)
                      setShowIntelPanel(false)
                    }}
                    className="rounded border border-slate-700 px-2.5 py-1 text-xs"
                  >
                    {showGroupInfo ? 'Hide Info' : 'Group Info'}
                  </button>
                )}
              </div>
            </header>

            <div className="flex flex-1 min-h-0 flex-col md:flex-row">
              <MessageTimeline conversationId={active.id} currentUserId={user.id} />
              {showIntelPanel && (
                <ContextualIntelligencePanel
                  conversation={active}
                  onClose={() => setShowIntelPanel(false)}
                />
              )}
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
        ) : showGlobalIntel ? (
          <div className="flex flex-1 min-h-0 flex-col">
            <div className="md:hidden flex items-center border-b border-slate-800 p-2">
              <button
                type="button"
                onClick={() => setShowGlobalIntel(false)}
                className="rounded border border-slate-700 px-2 py-1 text-xs"
              >
                Chats
              </button>
            </div>
            <GlobalIntelligenceView onSelectConversation={handleSelect} />
          </div>
        ) : (
          <div className="flex flex-1 items-center justify-center p-6 text-sm text-slate-400">
            Select a conversation or open Global Intelligence.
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
