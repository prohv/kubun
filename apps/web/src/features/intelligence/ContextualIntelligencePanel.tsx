import { useEffect, useRef, useState } from 'react'
import { CheckCheck, RefreshCw, ShieldAlert, ShieldCheck, SlidersHorizontal, Sparkles } from 'lucide-react'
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
  onClose?: () => void
}

export function ContextualIntelligencePanel({
  conversation,
}: ContextualIntelligencePanelProps) {
  const [baselineMarker, setBaselineMarker] = useState<{ version: number; seqEnd: number } | null>(null)
  const [actionError, setActionError] = useState<string | null>(null)
  const [showSettingsMenu, setShowSettingsMenu] = useState(false)
  const pollTimeoutRef = useRef<ReturnType<typeof setTimeout> | null>(null)

  const intel = useConversationIntelligence(conversation.id, false)
  const snapVersion = intel.data?.intelligence?.snapshot?.version ?? 0
  const snapSeqEnd = intel.data?.intelligence?.snapshot?.source_sequence_end ?? 0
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

  const needsSetup = Boolean(
    aiSettings && (!aiSettings.ai_enabled || aiSettings.viewer_consent_status !== 'granted'),
  )

  const data = activeIntel.data?.intelligence

  return (
    <section className="flex flex-1 min-h-0 w-full flex-col overflow-y-auto bg-white dark:bg-[#131524] px-6 md:px-8 py-5 text-slate-900 dark:text-slate-100">
      <div className="mx-auto w-full max-w-4xl space-y-5">
        {/* Header + Primary Actions + Single Settings Popover */}
        <div className="relative flex flex-wrap items-center justify-between gap-3 border-b border-slate-100 dark:border-white/[0.07] pb-4">
          <div className="flex items-center gap-3 min-w-0">
            <div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-2xl bg-violet-50 dark:bg-violet-500/15 text-[#7C3AED] dark:text-violet-300">
              <Sparkles className="h-4 w-4" />
            </div>
            <div className="min-w-0">
              <h3 className="text-[15.5px] font-semibold tracking-tight">Intelligence</h3>
              <p className="mt-0.5 text-[11.5px] text-slate-400">
                {polling
                  ? 'Refreshing...'
                  : data?.is_stale
                    ? 'Updates pending'
                    : 'Snapshot up to date'}
                {usage.data
                  ? ` · ${usage.data.manual_refresh_remaining}/${usage.data.manual_refresh_limit} left (24h)`
                  : ''}
              </p>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            {conversation.unread_count > 0 && (
              <button
                type="button"
                onClick={() => markRead.mutate(undefined)}
                disabled={markRead.isPending}
                className="inline-flex items-center gap-1.5 rounded-full bg-violet-50 dark:bg-violet-500/15 px-3.5 py-1.5 text-xs font-semibold text-[#7C3AED] dark:text-violet-300 hover:bg-violet-100 dark:hover:bg-violet-500/25 transition cursor-pointer"
              >
                <CheckCheck className="h-3.5 w-3.5" />
                <span>Mark as Read</span>
              </button>
            )}

            <button
              type="button"
              onClick={handleRefresh}
              disabled={refresh.isPending || polling || !aiSettings?.ai_enabled}
              title={
                data?.is_stale
                  ? `${data.pending_messages_count} new messages — Refresh`
                  : 'Refresh intelligence'
              }
              className="inline-flex items-center gap-1.5 rounded-full bg-[#7C3AED] px-3.5 py-1.5 text-xs font-semibold text-white shadow-sm shadow-violet-600/20 hover:bg-[#6D28D9] disabled:opacity-40 transition cursor-pointer"
            >
              <RefreshCw
                className={`h-3.5 w-3.5 ${polling || refresh.isPending ? 'animate-spin' : ''}`}
              />
              <span>{data?.is_stale ? `${data.pending_messages_count} new msgs` : 'Refresh'}</span>
            </button>

            <button
              type="button"
              onClick={() => setShowSettingsMenu((v) => !v)}
              aria-label="Intelligence settings"
              aria-expanded={showSettingsMenu}
              title="Category, AI & Consent settings"
              className={`inline-flex h-8 w-8 items-center justify-center rounded-full transition cursor-pointer ${
                showSettingsMenu
                  ? 'bg-slate-900 text-white dark:bg-white dark:text-slate-900'
                  : 'bg-[#F4F5F9] dark:bg-[#1C1F33] text-slate-600 dark:text-slate-300 hover:bg-slate-200/70 dark:hover:bg-white/10'
              }`}
            >
              <SlidersHorizontal className="h-3.5 w-3.5" />
            </button>
          </div>

          {showSettingsMenu && (
            <div className="absolute right-0 top-full z-20 mt-2 w-72 rounded-2xl border border-slate-100 dark:border-white/10 bg-white dark:bg-[#1A1D2F] p-4 shadow-xl space-y-3.5 text-xs">
              <div className="flex items-center justify-between gap-2">
                <label
                  htmlFor="conv-category"
                  className="font-medium text-slate-500 dark:text-slate-400"
                >
                  Category
                </label>
                <select
                  id="conv-category"
                  value={conversation.category_id ?? ''}
                  onChange={(e) => assignCategory.mutate(e.target.value || null)}
                  disabled={assignCategory.isPending}
                  className="rounded-xl border border-slate-200 dark:border-white/10 bg-[#F8F9FC] dark:bg-[#131524] px-2.5 py-1 text-xs font-medium text-slate-800 dark:text-slate-100 focus:outline-none"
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
                  <div className="flex items-center justify-between border-t border-slate-100 dark:border-white/[0.07] pt-3">
                    <div>
                      <p className="font-medium text-slate-700 dark:text-slate-200">AI Summaries</p>
                      <p className="text-[11px] text-slate-400">
                        {aiSettings.granted_member_count}/{aiSettings.active_member_count} consented
                      </p>
                    </div>
                    {canToggleAI && (
                      <button
                        type="button"
                        onClick={() => toggleAI.mutate(!aiSettings.ai_enabled)}
                        disabled={toggleAI.isPending}
                        className={`rounded-full px-3 py-1 text-[11px] font-semibold transition cursor-pointer ${
                          aiSettings.ai_enabled
                            ? 'bg-emerald-50 dark:bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
                            : 'bg-[#F4F5F9] dark:bg-white/10 text-slate-700 dark:text-slate-200'
                        }`}
                      >
                        {aiSettings.ai_enabled ? 'Disable AI' : 'Enable AI'}
                      </button>
                    )}
                  </div>

                  <div className="flex items-center justify-between border-t border-slate-100 dark:border-white/[0.07] pt-3">
                    <span className="inline-flex items-center gap-1.5 text-slate-600 dark:text-slate-300">
                      <ShieldCheck className="h-3.5 w-3.5 text-[#7C3AED] dark:text-violet-400" />
                      <span className="capitalize">Consent: {aiSettings.viewer_consent_status}</span>
                    </span>
                    {aiSettings.viewer_consent_status !== 'granted' ? (
                      <button
                        type="button"
                        onClick={() => recordConsent.mutate('granted')}
                        disabled={recordConsent.isPending}
                        className="rounded-full bg-[#7C3AED] px-3 py-1 text-[11px] font-semibold text-white cursor-pointer"
                      >
                        Grant Consent
                      </button>
                    ) : (
                      <button
                        type="button"
                        onClick={() => {
                          recordConsent.mutate('revoked')
                          setShowSettingsMenu(false)
                        }}
                        disabled={recordConsent.isPending}
                        className="rounded-full px-2.5 py-1 text-[11px] font-medium text-rose-500 hover:bg-rose-50 dark:hover:bg-rose-500/10 cursor-pointer"
                      >
                        Revoke
                      </button>
                    )}
                  </div>
                </>
              )}
            </div>
          )}
        </div>

        {/* Fallback prompt only shown when AI is off or consent is missing */}
        {needsSetup && aiSettings && (
          <div className="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-amber-200/70 dark:border-amber-500/20 bg-amber-50/70 dark:bg-amber-500/10 px-4 py-2.5 text-xs">
            <span className="inline-flex items-center gap-2 font-medium text-amber-900 dark:text-amber-200">
              <ShieldAlert className="h-4 w-4 shrink-0 text-amber-600 dark:text-amber-300" />
              {!aiSettings.ai_enabled
                ? 'AI summaries are disabled for this conversation.'
                : 'Grant your consent to include this chat in AI summaries.'}
            </span>
            <div className="flex items-center gap-2">
              {aiSettings.viewer_consent_status !== 'granted' && (
                <button
                  type="button"
                  onClick={() => recordConsent.mutate('granted')}
                  disabled={recordConsent.isPending}
                  className="rounded-full bg-[#7C3AED] px-3 py-1 text-[11px] font-semibold text-white cursor-pointer"
                >
                  Grant Consent
                </button>
              )}
              {!aiSettings.ai_enabled && canToggleAI && (
                <button
                  type="button"
                  onClick={() => toggleAI.mutate(true)}
                  disabled={toggleAI.isPending}
                  className="rounded-full bg-slate-900 dark:bg-white px-3 py-1 text-[11px] font-semibold text-white dark:text-slate-900 cursor-pointer"
                >
                  Enable AI
                </button>
              )}
            </div>
          </div>
        )}

        {actionError && <p className="text-xs text-rose-500">{actionError}</p>}
        {intel.isLoading && <p className="text-xs text-slate-400">Loading intelligence...</p>}

        {data?.snapshot?.payload ? (
          <SnapshotSections payload={data.snapshot.payload} />
        ) : (
          !intel.isLoading && (
            <p className="rounded-2xl border border-dashed border-slate-200 dark:border-white/10 p-4 text-xs leading-relaxed text-slate-400">
              No snapshot yet. Enable AI, ensure all participants grant consent, and send messages or click Refresh.
            </p>
          )
        )}
      </div>
    </section>
  )
}
