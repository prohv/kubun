import { useState } from 'react'
import type { AuthUser } from '../auth/types'
import { useConversations } from './api'
import { ConversationSidebar } from './ConversationSidebar'

export function WorkspaceShell({ user }: { user: AuthUser }) {
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const conversations = useConversations()

  const active = conversations.data?.conversations.find((c) => c.id === selectedId) ?? null
  const activeTitle = active
    ? active.type === 'group'
      ? active.name
      : active.peer_username
        ? `@${active.peer_username}`
        : 'Direct Message'
    : null

  return (
    <div className="flex h-screen w-full flex-col md:flex-row bg-slate-950 text-slate-100">
      <div className={`${selectedId ? 'hidden md:flex' : 'flex'} h-full w-full md:w-72 lg:w-80 shrink-0`}>
        <ConversationSidebar
          user={user}
          selectedId={selectedId}
          onSelect={setSelectedId}
        />
      </div>

      <main className={`${selectedId ? 'flex' : 'hidden md:flex'} flex-1 min-w-0 flex-col`}>
        {active ? (
          <>
            <header className="flex items-center justify-between gap-2 border-b border-slate-800 p-3">
              <div className="flex items-center gap-2 min-w-0">
                <button
                  type="button"
                  onClick={() => setSelectedId(null)}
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
            </header>
            <div className="flex flex-1 items-center justify-center p-6 text-sm text-slate-400">
              Messaging & WebSocket timeline will connect here in Slice 4.
            </div>
          </>
        ) : (
          <div className="flex flex-1 items-center justify-center p-6 text-sm text-slate-400">
            Select a conversation or start a new one.
          </div>
        )}
      </main>
    </div>
  )
}
