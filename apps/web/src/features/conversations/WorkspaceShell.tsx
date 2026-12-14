import { useEffect, useState } from 'react'
import { ArrowLeft, CheckCheck, Info, Lock, MessageSquare, Sparkles } from 'lucide-react'
import { Avatar } from '../../components/Avatar'
import { useTheme } from '../../lib/useTheme'
import type { AuthUser } from '../auth/types'
import { ensureDeviceRegistered } from '../e2ee/api'
import { KeyBackupModal } from '../e2ee/KeyBackupModal'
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
import { ProfileRail } from './ProfileRail'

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
  const [showKeyBackup, setShowKeyBackup] = useState(false)
  const [inviteToken, setInviteToken] = useState<string | null>(() => {
    const token = readInitialInviteToken()
    return token ? token : null
  })

  useEffect(() => {
    void ensureDeviceRegistered(user.id).catch(() => {
      // Device registration retries lazily when sending/receiving E2EE messages.
    })
  }, [user.id])

  const { theme, toggleTheme } = useTheme()
  useRealtimeSync(user.id)
  const conversations = useConversations()
  const markRead = useMarkAsRead(selectedId ?? '')

  const active = conversations.data?.conversations.find((c) => c.id === selectedId) ?? null
  const activeTitle = active
    ? active.type === 'group'
      ? active.name
      : active.peer_display_name || (active.peer_username ? `@${active.peer_username}` : 'Direct Message')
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
    <div className="flex h-screen w-full overflow-hidden bg-white dark:bg-[#131524] text-slate-900 dark:text-slate-100">
      {/* Left Midnight Profile & Navigation Rail */}
      <ProfileRail
        user={user}
        theme={theme}
        showGlobalIntel={showGlobalIntel && !selectedId}
        onToggleTheme={toggleTheme}
        onOpenGlobalIntel={handleOpenGlobalIntel}
        onOpenNewGroup={() => setShowNewGroup(true)}
        onOpenJoinInvite={() => setInviteToken('')}
        onOpenKeyBackup={() => setShowKeyBackup(true)}
      />

      {/* Center Stage: Active Chat (Messages / Contextual Intelligence / Group Info) OR Global Intelligence */}
      <main
        className={`${
          selectedId || showGlobalIntel ? 'flex' : 'hidden md:flex'
        } flex-1 min-w-0 flex-col bg-white dark:bg-[#131524]`}
      >
        {active ? (
          <>
            <header className="flex h-[68px] shrink-0 items-center justify-between gap-3 border-b border-slate-100 dark:border-white/[0.07] px-4 md:px-6">
              <div className="flex items-center gap-3 min-w-0">
                <button
                  type="button"
                  onClick={() => {
                    setSelectedId(null)
                    setShowGroupInfo(false)
                    setShowIntelPanel(false)
                  }}
                  aria-label="Back"
                  className="md:hidden inline-flex h-8 w-8 items-center justify-center rounded-full border border-slate-200 dark:border-white/10 text-slate-600 dark:text-slate-300"
                >
                  <ArrowLeft className="h-4 w-4" />
                </button>
                <Avatar
                  name={activeTitle || 'Chat'}
                  src={active.type === 'direct' ? active.peer_avatar_url : active.avatar_url}
                  size="md"
                  online={active.ai_enabled}
                />
                <div className="min-w-0">
                  <h2 className="truncate text-[15px] font-semibold tracking-[-0.015em] text-slate-900 dark:text-white">
                    {activeTitle}
                  </h2>
                  <p className="flex items-center gap-1.5 truncate text-[11.5px] font-medium text-slate-400">
                    <span>{active.type === 'group' ? 'Group' : 'Direct'} ·</span>
                    {active.encryption_mode === 'e2ee' ? (
                      <span className="inline-flex items-center gap-1 text-emerald-600 dark:text-emerald-400">
                        <Lock className="h-3 w-3" />
                        <span>E2EE Protected</span>
                      </span>
                    ) : (
                      <span>{active.ai_enabled ? 'AI Enabled' : 'AI Disabled'}</span>
                    )}
                    {active.category_name ? <span>· {active.category_name}</span> : null}
                  </p>
                </div>
              </div>

              <div className="flex shrink-0 items-center gap-2">
                {active.unread_count > 0 && (
                  <button
                    type="button"
                    onClick={() => markRead.mutate(undefined)}
                    disabled={markRead.isPending}
                    className="inline-flex items-center gap-1.5 rounded-full bg-violet-50 dark:bg-violet-500/15 px-3 py-1.5 text-xs font-semibold text-[#7C3AED] dark:text-violet-300 hover:bg-violet-100 dark:hover:bg-violet-500/25 transition cursor-pointer"
                  >
                    <CheckCheck className="h-3.5 w-3.5" />
                    <span>Mark as Read ({active.unread_count})</span>
                  </button>
                )}

                <button
                  type="button"
                  onClick={() => {
                    setShowIntelPanel((v) => !v)
                    setShowGroupInfo(false)
                  }}
                  className={`inline-flex items-center gap-1.5 rounded-full px-3 py-1.5 text-xs font-semibold transition cursor-pointer ${
                    showIntelPanel
                      ? 'bg-[#7C3AED] text-white shadow-sm shadow-violet-500/25'
                      : 'bg-[#F4F5F9] dark:bg-[#1C1F33] text-slate-700 dark:text-slate-200 hover:bg-slate-200/70 dark:hover:bg-white/10'
                  }`}
                >
                  {showIntelPanel ? (
                    <>
                      <MessageSquare className="h-3.5 w-3.5" />
                      <span>Back to Chat</span>
                    </>
                  ) : (
                    <>
                      <Sparkles className="h-3.5 w-3.5" />
                      <span>Intelligence</span>
                    </>
                  )}
                </button>

                {active.type === 'group' && (
                  <button
                    type="button"
                    onClick={() => {
                      setShowGroupInfo((v) => !v)
                      setShowIntelPanel(false)
                    }}
                    className={`inline-flex items-center gap-1.5 rounded-full px-3 py-1.5 text-xs font-semibold transition cursor-pointer ${
                      showGroupInfo
                        ? 'bg-slate-900 text-white dark:bg-white dark:text-slate-900'
                        : 'bg-[#F4F5F9] dark:bg-[#1C1F33] text-slate-700 dark:text-slate-200 hover:bg-slate-200/70 dark:hover:bg-white/10'
                    }`}
                  >
                    <Info className="h-3.5 w-3.5" />
                    <span className="hidden sm:inline">
                      {showGroupInfo ? 'Back to Chat' : 'Group Info'}
                    </span>
                  </button>
                )}
              </div>
            </header>

            <div className="flex flex-1 min-h-0 flex-col">
              {showIntelPanel ? (
                <ContextualIntelligencePanel
                  conversation={active}
                  onClose={() => setShowIntelPanel(false)}
                />
              ) : active.type === 'group' && showGroupInfo ? (
                <GroupInfoPanel
                  conversation={active}
                  currentUserId={user.id}
                  onClose={() => setShowGroupInfo(false)}
                  onLeft={() => {
                    setShowGroupInfo(false)
                    setSelectedId(null)
                  }}
                />
              ) : (
                <MessageTimeline
                  conversationId={active.id}
                  currentUserId={user.id}
                  encryptionMode={active.encryption_mode}
                />
              )}
            </div>
          </>
        ) : showGlobalIntel ? (
          <div className="flex flex-1 min-h-0 flex-col">
            <div className="md:hidden flex items-center justify-between border-b border-slate-100 dark:border-white/[0.07] px-4 py-2.5">
              <button
                type="button"
                onClick={() => setShowGlobalIntel(false)}
                className="inline-flex items-center gap-1.5 rounded-full bg-[#F4F5F9] dark:bg-[#1C1F33] px-3 py-1.5 text-xs font-semibold"
              >
                <ArrowLeft className="h-3.5 w-3.5" />
                <span>Chats</span>
              </button>
              <span className="text-xs font-semibold text-slate-600 dark:text-slate-300">
                Global Intelligence
              </span>
            </div>
            <GlobalIntelligenceView onSelectConversation={handleSelect} />
          </div>
        ) : (
          <div className="flex flex-1 items-center justify-center p-6 text-sm text-slate-400">
            Select a conversation or open Global Intelligence.
          </div>
        )}
      </main>

      {/* Right Column: Persistent Chats & Groups List */}
      <div
        className={`${
          selectedId || showGlobalIntel ? 'hidden md:flex' : 'flex'
        } h-full w-full md:w-80 lg:w-[340px] shrink-0 border-l border-slate-100 dark:border-white/[0.07]`}
      >
        <ConversationSidebar
          user={user}
          selectedId={selectedId}
          showGlobalIntel={showGlobalIntel && !selectedId}
          theme={theme}
          onToggleTheme={toggleTheme}
          onSelect={handleSelect}
          onOpenGlobalIntel={handleOpenGlobalIntel}
          onOpenNewGroup={() => setShowNewGroup(true)}
          onOpenJoinInvite={() => setInviteToken('')}
        />
      </div>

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
      {showKeyBackup && (
        <KeyBackupModal userId={user.id} onClose={() => setShowKeyBackup(false)} />
      )}
    </div>
  )
}
