import { useState } from 'react'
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
    <div className="flex flex-1 min-h-0 flex-col overflow-y-auto p-4 space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-slate-800 pb-3">
        <div>
          <h2 className="text-base font-semibold">Global Intelligence</h2>
          <p className="text-xs text-slate-400">
            Cross-conversation summaries from AI-enabled chats
          </p>
        </div>
        {usage.data && (
          <div className="text-xs text-slate-300 border border-slate-800 rounded px-2.5 py-1">
            Manual refreshes: {usage.data.manual_refresh_remaining}/{usage.data.manual_refresh_limit} left (24h)
          </div>
        )}
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <button
          type="button"
          onClick={() => setSelectedCategoryId(null)}
          className={`rounded border px-2.5 py-1 text-xs ${
            selectedCategoryId === null ? 'border-slate-300 font-semibold' : 'border-slate-800 text-slate-400'
          }`}
        >
          All
        </button>
        {categories.data?.categories?.map((cat) => (
          <div key={cat.id} className="flex items-center gap-1">
            <button
              type="button"
              onClick={() => setSelectedCategoryId(cat.id)}
              className={`rounded border px-2.5 py-1 text-xs ${
                selectedCategoryId === cat.id
                  ? 'border-slate-300 font-semibold'
                  : 'border-slate-800 text-slate-400'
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
                className="rounded border border-slate-800 px-1.5 py-1 text-[11px] text-slate-400"
              >
                ×
              </button>
            )}
          </div>
        ))}
      </div>

      <form onSubmit={handleCreateCategory} className="flex flex-wrap items-center gap-2">
        <input
          type="text"
          value={newCategoryName}
          onChange={(e) => setNewCategoryName(e.target.value)}
          placeholder="New custom category..."
          maxLength={32}
          className="rounded border border-slate-700 bg-slate-900 px-2.5 py-1 text-xs"
        />
        <button
          type="submit"
          disabled={createCategory.isPending || !newCategoryName.trim()}
          className="rounded border border-slate-700 px-2.5 py-1 text-xs"
        >
          + Add Category
        </button>
        {errorMsg && <span className="text-xs text-red-400">{errorMsg}</span>}
      </form>

      {globalIntel.isLoading && <p className="text-xs text-slate-400">Loading intelligence...</p>}
      {globalIntel.isError && (
        <p className="text-xs text-red-400">Failed to load global intelligence.</p>
      )}

      {!globalIntel.isLoading && (globalIntel.data?.items?.length ?? 0) === 0 && (
        <div className="rounded border border-slate-800 p-4 text-xs text-slate-400">
          No intelligence snapshots yet for this filter. Enable AI and grant consent in a conversation to see insights here.
        </div>
      )}

      <div className="grid grid-cols-1 lg:grid-cols-2 gap-3">
        {globalIntel.data?.items?.map((item) => (
          <section
            key={item.conversation_id}
            className="flex flex-col justify-between gap-3 rounded border border-slate-800 p-3"
          >
            <div className="space-y-2">
              <div className="flex items-start justify-between gap-2">
                <div className="min-w-0">
                  <h3 className="truncate text-sm font-semibold">
                    {item.conversation_name || 'Direct Message'}
                  </h3>
                  <p className="text-[11px] text-slate-400">
                    {item.category_name ? `${item.category_name} · ` : ''}
                    {item.is_stale
                      ? `${item.pending_messages_count} new messages`
                      : 'Up to date'}
                  </p>
                </div>
                <button
                  type="button"
                  onClick={() => onSelectConversation(item.conversation_id)}
                  className="shrink-0 rounded border border-slate-700 px-2 py-1 text-xs"
                >
                  Open Chat
                </button>
              </div>

              {item.snapshot?.payload && <SnapshotSections payload={item.snapshot.payload} />}
            </div>
          </section>
        ))}
      </div>
    </div>
  )
}
