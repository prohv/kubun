import { useState } from 'react'
import { ArrowUpRight, Plus, Sparkles, X } from 'lucide-react'
import {
  useAIUsage,
  useCategories,
  useCreateCategory,
  useDeleteCategory,
  useGlobalIntelligence,
} from './api'
import { SnapshotSections } from './SnapshotSections'

interface GlobalIntelligenceViewProps {
  onSelectConversation: (conversationId: string) => void
}

export function GlobalIntelligenceView({ onSelectConversation }: GlobalIntelligenceViewProps) {
  const [selectedCategoryId, setSelectedCategoryId] = useState<string | null>(null)
  const [newCategoryName, setNewCategoryName] = useState('')
  const [errorMsg, setErrorMsg] = useState<string | null>(null)

  const categories = useCategories()
  const createCategory = useCreateCategory()
  const deleteCategory = useDeleteCategory()
  const globalIntel = useGlobalIntelligence(selectedCategoryId)
  const usage = useAIUsage()

  async function handleCreateCategory(e: React.FormEvent) {
    e.preventDefault()
    const trimmed = newCategoryName.trim()
    if (!trimmed) return
    setErrorMsg(null)
    try {
      await createCategory.mutateAsync({ name: trimmed })
      setNewCategoryName('')
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : 'Failed to create category')
    }
  }

  return (
    <div className="flex flex-1 min-h-0 flex-col overflow-y-auto bg-white dark:bg-[#131524] px-5 md:px-8 py-6 space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-100 dark:border-white/[0.07] pb-5">
        <div className="flex items-center gap-3">
          <div className="flex h-10 w-10 items-center justify-center rounded-2xl bg-violet-50 dark:bg-violet-500/15 text-[#7C3AED] dark:text-violet-300">
            <Sparkles className="h-5 w-5" />
          </div>
          <div>
            <h2 className="text-[18px] font-semibold tracking-[-0.02em] text-slate-900 dark:text-white">
              Global Intelligence
            </h2>
            <p className="text-xs text-slate-500 dark:text-slate-400">
              Cross-conversation summaries from AI-enabled chats
            </p>
          </div>
        </div>
        {usage.data && (
          <div className="rounded-full bg-[#F4F5F9] dark:bg-[#1C1F33] px-3.5 py-1.5 text-xs font-medium text-slate-600 dark:text-slate-300">
            Manual refreshes: {usage.data.manual_refresh_remaining}/{usage.data.manual_refresh_limit} left (24h)
          </div>
        )}
      </div>

      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            onClick={() => setSelectedCategoryId(null)}
            className={`rounded-full px-3.5 py-1.5 text-xs font-semibold transition cursor-pointer ${
              selectedCategoryId === null
                ? 'bg-[#7C3AED] text-white shadow-sm shadow-violet-600/20'
                : 'bg-[#F4F5F9] dark:bg-[#1C1F33] text-slate-600 dark:text-slate-300 hover:bg-slate-200/70 dark:hover:bg-white/10'
            }`}
          >
            All
          </button>
          {categories.data?.categories?.map((cat) => (
            <div key={cat.id} className="flex items-center gap-1">
              <button
                type="button"
                onClick={() => setSelectedCategoryId(cat.id)}
                className={`rounded-full px-3.5 py-1.5 text-xs font-semibold transition cursor-pointer ${
                  selectedCategoryId === cat.id
                    ? 'bg-[#7C3AED] text-white shadow-sm shadow-violet-600/20'
                    : 'bg-[#F4F5F9] dark:bg-[#1C1F33] text-slate-600 dark:text-slate-300 hover:bg-slate-200/70 dark:hover:bg-white/10'
                }`}
              >
                {cat.name}
              </button>
              {!cat.is_default && (
                <button
                  type="button"
                  aria-label={`Delete category ${cat.name}`}
                  onClick={() => {
                    if (selectedCategoryId === cat.id) setSelectedCategoryId(null)
                    deleteCategory.mutate(cat.id)
                  }}
                  className="inline-flex h-6 w-6 items-center justify-center rounded-full bg-[#F4F5F9] dark:bg-[#1C1F33] text-slate-400 hover:text-rose-500 transition"
                >
                  <X className="h-3 w-3" />
                </button>
              )}
            </div>
          ))}
        </div>

        <form onSubmit={handleCreateCategory} className="flex items-center gap-2">
          <input
            type="text"
            value={newCategoryName}
            onChange={(e) => setNewCategoryName(e.target.value)}
            placeholder="New custom category..."
            maxLength={32}
            className="rounded-full bg-[#F4F5F9] dark:bg-[#1C1F33] px-3.5 py-1.5 text-xs text-slate-900 dark:text-slate-100 placeholder:text-slate-400 focus:outline-none focus:ring-2 focus:ring-violet-500/40"
          />
          <button
            type="submit"
            disabled={createCategory.isPending || !newCategoryName.trim()}
            className="inline-flex items-center gap-1 rounded-full bg-slate-900 dark:bg-white px-3.5 py-1.5 text-xs font-semibold text-white dark:text-slate-900 disabled:opacity-40 transition cursor-pointer"
          >
            <Plus className="h-3.5 w-3.5" />
            <span>Add Category</span>
          </button>
        </form>
      </div>

      {errorMsg && <p className="text-xs text-rose-500">{errorMsg}</p>}
      {globalIntel.isLoading && <p className="text-xs text-slate-400">Loading intelligence...</p>}
      {globalIntel.isError && (
        <p className="text-xs text-rose-500">Failed to load global intelligence.</p>
      )}

      {!globalIntel.isLoading && (globalIntel.data?.items?.length ?? 0) === 0 && (
        <div className="rounded-2xl border border-dashed border-slate-200 dark:border-white/10 p-6 text-center text-xs text-slate-400">
          No intelligence snapshots yet for this filter. Enable AI and grant consent in a conversation to see insights here.
        </div>
      )}

      <div className="grid grid-cols-1 xl:grid-cols-2 gap-4">
        {globalIntel.data?.items?.map((item) => (
          <section
            key={item.conversation_id}
            className="flex flex-col justify-between gap-4 rounded-2xl border border-slate-100 dark:border-white/[0.07] bg-white dark:bg-[#171A2B] p-5 shadow-[0_2px_10px_rgba(15,23,42,0.03)]"
          >
            <div className="space-y-3">
              <div className="flex items-start justify-between gap-3">
                <div className="min-w-0">
                  <h3 className="truncate text-[15px] font-semibold tracking-[-0.01em] text-slate-900 dark:text-white">
                    {item.conversation_name || 'Direct Message'}
                  </h3>
                  <div className="mt-1 flex flex-wrap items-center gap-1.5 text-[11px] font-medium">
                    {item.category_name && (
                      <span className="rounded-full bg-[#E6F8FC] dark:bg-cyan-500/15 px-2 py-0.5 text-cyan-700 dark:text-cyan-300">
                        {item.category_name}
                      </span>
                    )}
                    <span
                      className={`rounded-full px-2 py-0.5 ${
                        item.is_stale
                          ? 'bg-amber-50 dark:bg-amber-500/15 text-amber-700 dark:text-amber-300'
                          : 'bg-emerald-50 dark:bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
                      }`}
                    >
                      {item.is_stale
                        ? `${item.pending_messages_count} new messages`
                        : 'Up to date'}
                    </span>
                  </div>
                </div>
                <button
                  type="button"
                  onClick={() => onSelectConversation(item.conversation_id)}
                  className="inline-flex shrink-0 items-center gap-1 rounded-full bg-[#F4F5F9] dark:bg-[#1C1F33] px-3 py-1.5 text-xs font-semibold text-slate-700 dark:text-slate-200 hover:bg-[#7C3AED] hover:text-white transition cursor-pointer"
                >
                  <span>Open Chat</span>
                  <ArrowUpRight className="h-3.5 w-3.5" />
                </button>
              </div>

              {item.snapshot?.payload && <SnapshotSections payload={item.snapshot.payload} />}
            </div>

            {item.snapshot && (
              <p className="border-t border-slate-100 dark:border-white/[0.07] pt-3 text-[11px] text-slate-400">
                v{item.snapshot.version} · msgs {item.snapshot.source_sequence_start}–
                {item.snapshot.source_sequence_end}
              </p>
            )}
          </section>
        ))}
      </div>
    </div>
  )
}
