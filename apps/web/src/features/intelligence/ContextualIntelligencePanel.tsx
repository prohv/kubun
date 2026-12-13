import { useEffect, useRef, useState } from 'react'
import type { ConversationSummary } from '../conversations/types'
import { useMarkAsRead } from '../messaging/api'
import {
  useAISettings,
  useAIUsage,
  useAssignConversationCategory,
  useCategories,
  useConversationIntelligence,
  useRecordConsent,
  useRefreshIntelligence,
  useToggleAISettings,
} from './api'
import { SnapshotSections } from './SnapshotSections'

interface ContextualIntelligencePanelProps {
  conversation: ConversationSummary
  onClose: () => void
}

export function ContextualIntelligencePanel({
  conversation,
  onClose,
}: ContextualIntelligencePanelProps) {
  const [baselineMarker, setBaselineMarker] = useState<{ version: number; seqEnd: number } | null>(null)
  const [actionError, setActionError] = useState<string | null>(null)
  const pollTimeoutRef = useRef<ReturnType<typeof setTimeout> | null>(null)

  const intel = useConversationIntelligence(conversation.id, false)
  const snapVersion = intel.data?.intelligence.snapshot?.version ?? 0
  const snapSeqEnd = intel.data?.intelligence.snapshot?.source_sequence_end ?? 0
  const polling =
    baselineMarker !== null &&
    snapVersion <= baselineMarker.version &&
    snapSeqEnd <= baselineMarker.seqEnd

  const polledIntel = useConversationIntelligence(conversation.id, polling ? 2000 : false)
  const activeIntel = polledIntel.data ? polledIntel : intel

  const settings = useAISettings(conversation.id)
  const categories = useCategories()
  const usage = useAIUsage()

  const assignCategory = useAssignConversationCategory(conversation.id)
  const toggleAI = useToggleAISettings(conversation.id)
  const recordConsent = useRecordConsent(conversation.id)
  const refresh = useRefreshIntelligence(conversation.id)
  const markRead = useMarkAsRead(conversation.id)

  useEffect(() => {
    return () => {
      if (pollTimeoutRef.current) clearTimeout(pollTimeoutRef.current)
    }
  }, [])

  async function handleRefresh() {
    setActionError(null)
    const marker = { version: snapVersion, seqEnd: snapSeqEnd }
    try {
      const res = await refresh.mutateAsync()
      if (res.status === 'queued') {
        setBaselineMarker(marker)
        if (pollTimeoutRef.current) clearTimeout(pollTimeoutRef.current)
        pollTimeoutRef.current = setTimeout(() => {
          setBaselineMarker(null)
        }, 30_000)
      }
    } catch (err) {
      setActionError(err instanceof Error ? err.message : 'Failed to refresh intelligence')
    }
  }

  const aiSettings = settings.data?.ai_settings
  const canToggleAI =
    aiSettings &&
    aiSettings.encryption_mode !== 'e2ee' &&
    (aiSettings.type === 'direct' ||
      aiSettings.viewer_role === 'owner' ||
      aiSettings.viewer_role === 'admin')

  const data = activeIntel.data?.intelligence

  return (
    <aside className="flex h-full w-full md:w-80 lg:w-96 shrink-0 flex-col border-t md:border-t-0 md:border-l border-slate-800 bg-slate-950 p-3 overflow-y-auto space-y-4">
      <div className="flex items-center justify-between gap-2 border-b border-slate-800 pb-2">
        <h3 className="text-sm font-semibold">Intelligence</h3>
        <button
          type="button"
          onClick={onClose}
          className="rounded border border-slate-700 px-2 py-0.5 text-xs"
        >
          Close
        </button>
      </div>

      {conversation.unread_count > 0 && (
        <div className="flex items-center justify-between gap-2 rounded border border-slate-800 p-2 text-xs">
          <span>{conversation.unread_count} unread messages</span>
          <button
            type="button"
            onClick={() => markRead.mutate(undefined)}
            disabled={markRead.isPending}
            className="rounded border border-slate-700 px-2 py-1 text-xs"
          >
            Mark as Read
          </button>
        </div>
      )}

      <div className="space-y-2 rounded border border-slate-800 p-2.5 text-xs">
        <div className="flex items-center justify-between gap-2">
          <label htmlFor="conv-category" className="text-slate-400">
            Category
          </label>
          <select
            id="conv-category"
            value={conversation.category_id ?? ''}
            onChange={(e) => assignCategory.mutate(e.target.value || null)}
            disabled={assignCategory.isPending}
            className="rounded border border-slate-700 bg-slate-900 px-2 py-1 text-xs"
          >
            <option value="">Uncategorized</option>
            {categories.data?.categories.map((c) => (
              <option key={c.id} value={c.id}>
                {c.name}
              </option>
            ))}
          </select>
        </div>

        {aiSettings && (
          <>
            <div className="flex items-center justify-between gap-2">
              <span className="text-slate-400">
                AI ({aiSettings.granted_member_count}/{aiSettings.active_member_count} consented)
              </span>
              {canToggleAI && (
                <button
                  type="button"
                  onClick={() => toggleAI.mutate(!aiSettings.ai_enabled)}
                  disabled={toggleAI.isPending}
                  className="rounded border border-slate-700 px-2 py-0.5 text-xs"
                >
                  {aiSettings.ai_enabled ? 'Disable AI' : 'Enable AI'}
                </button>
              )}
            </div>

            <div className="flex items-center justify-between gap-2">
              <span className="text-slate-400">
                Your consent: <strong className="text-slate-200">{aiSettings.viewer_consent_status}</strong>
              </span>
              <div className="flex gap-1">
                {aiSettings.viewer_consent_status !== 'granted' ? (
                  <button
                    type="button"
                    onClick={() => recordConsent.mutate('granted')}
                    disabled={recordConsent.isPending}
                    className="rounded border border-slate-700 px-2 py-0.5 text-xs"
                  >
                    Grant Consent
                  </button>
                ) : (
                  <button
                    type="button"
                    onClick={() => recordConsent.mutate('revoked')}
                    disabled={recordConsent.isPending}
                    className="rounded border border-slate-700 px-2 py-0.5 text-xs"
                  >
                    Revoke Consent
                  </button>
                )}
              </div>
            </div>
          </>
        )}
      </div>

      <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
        <div className="text-slate-400">
          {polling
            ? 'Refreshing...'
            : data?.is_stale
              ? `${data.pending_messages_count} new messages`
              : 'Snapshot up to date'}
        </div>
        <button
          type="button"
          onClick={handleRefresh}
          disabled={refresh.isPending || polling || !aiSettings?.ai_enabled}
          className="rounded border border-slate-700 px-2.5 py-1 text-xs disabled:opacity-50"
        >
          {data?.is_stale ? `${data.pending_messages_count} new messages — Refresh` : 'Refresh'}
        </button>
      </div>

      {usage.data && (
        <p className="text-[11px] text-slate-400">
          Manual refreshes remaining: {usage.data.manual_refresh_remaining}/{usage.data.manual_refresh_limit} (24h)
        </p>
      )}

      {actionError && <p className="text-xs text-red-400">{actionError}</p>}
      {intel.isLoading && <p className="text-xs text-slate-400">Loading intelligence...</p>}

      {data?.snapshot?.payload ? (
        <SnapshotSections payload={data.snapshot.payload} />
      ) : (
        !intel.isLoading && (
          <p className="text-xs text-slate-400">
            No snapshot yet. Enable AI, ensure all participants grant consent, and send messages or click Refresh.
          </p>
        )
      )}
    </aside>
  )
}
