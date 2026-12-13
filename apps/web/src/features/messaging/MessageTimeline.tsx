import { useMemo, useState, type FormEvent } from 'react'
import { ApiError } from '../../lib/api'
import {
  useDeleteMessage,
  useEditMessage,
  useMessagesInfinite,
  useSendMessage,
} from './api'
import type { MessageItem } from './types'

interface Props {
  conversationId: string
  currentUserId: string
}

export function MessageTimeline({ conversationId, currentUserId }: Props) {
  const [draft, setDraft] = useState('')
  const [replyTo, setReplyTo] = useState<MessageItem | null>(null)
  const [editingId, setEditingId] = useState<string | null>(null)
  const [editDraft, setEditDraft] = useState('')

  const query = useMessagesInfinite(conversationId)
  const send = useSendMessage(conversationId)
  const editMsg = useEditMessage(conversationId)
  const deleteMsg = useDeleteMessage(conversationId)

  // Pages arrive newest-first; reverse into chronological order for display.
  const orderedMessages = useMemo(() => {
    const all = query.data?.pages.flatMap((p) => p.messages) ?? []
    const byId = new Map<string, MessageItem>()
    for (const m of all) {
      if (!byId.has(m.id)) byId.set(m.id, m)
    }
    return Array.from(byId.values()).sort((a, b) => a.sequence_number - b.sequence_number)
  }, [query.data])

  function handleSend(e: FormEvent) {
    e.preventDefault()
    const body = draft.trim()
    if (!body) return
    send.mutate(
      { body, reply_to_message_id: replyTo?.id },
      {
        onSuccess: () => {
          setDraft('')
          setReplyTo(null)
        },
      },
    )
  }

  function handleSaveEdit(messageId: string) {
    const body = editDraft.trim()
    if (!body) return
    editMsg.mutate(
      { messageId, body },
      {
        onSuccess: () => {
          setEditingId(null)
          setEditDraft('')
        },
      },
    )
  }

  return (
    <div className="flex flex-1 min-h-0 flex-col">
      <div className="ph-no-capture flex-1 overflow-y-auto p-3 space-y-2">
        {query.hasNextPage && (
          <div className="text-center">
            <button
              type="button"
              onClick={() => void query.fetchNextPage()}
              disabled={query.isFetchingNextPage}
              className="rounded border border-slate-700 px-3 py-1 text-xs"
            >
              {query.isFetchingNextPage ? 'Loading...' : 'Load older messages'}
            </button>
          </div>
        )}

        {query.isLoading && <p className="text-xs text-slate-400">Loading messages...</p>}

        {orderedMessages.map((m) => {
          const isMine = m.sender_id === currentUserId
          const isDeleted = Boolean(m.deleted_at)

          return (
            <div
              key={m.id}
              className={`rounded border border-slate-800 p-2.5 text-sm ${
                isMine ? 'ml-auto max-w-xl bg-slate-900/70' : 'mr-auto max-w-xl bg-slate-950'
              }`}
            >
              <div className="flex items-center justify-between gap-3 text-xs text-slate-400">
                <span>@{m.sender_username || 'user'}</span>
                <span>#{m.sequence_number}</span>
              </div>

              {m.reply_to_message_id && (
                <p className="mt-1 text-xs text-slate-500">Replying to message</p>
              )}

              {editingId === m.id ? (
                <div className="mt-1 flex gap-2">
                  <input
                    type="text"
                    value={editDraft}
                    onChange={(e) => setEditDraft(e.target.value)}
                    className="flex-1 rounded border border-slate-700 bg-slate-900 px-2 py-1 text-xs"
                  />
                  <button
                    type="button"
                    onClick={() => handleSaveEdit(m.id)}
                    className="rounded border border-slate-700 px-2 py-1 text-xs"
                  >
                    Save
                  </button>
                  <button
                    type="button"
                    onClick={() => setEditingId(null)}
                    className="rounded border border-slate-700 px-2 py-1 text-xs"
                  >
                    Cancel
                  </button>
                </div>
              ) : (
                <p className={`mt-1 whitespace-pre-wrap break-words ${isDeleted ? 'italic text-slate-500' : ''}`}>
                  {isDeleted ? '[deleted]' : m.body}
                </p>
              )}

              {!isDeleted && editingId !== m.id && (
                <div className="mt-1.5 flex items-center gap-2 text-xs text-slate-400">
                  {m.edited_at && <span>(edited)</span>}
                  <button type="button" onClick={() => setReplyTo(m)} className="hover:underline">
                    Reply
                  </button>
                  {isMine && (
                    <>
                      <button
                        type="button"
                        onClick={() => {
                          setEditingId(m.id)
                          setEditDraft(m.body)
                        }}
                        className="hover:underline"
                      >
                        Edit
                      </button>
                      <button
                        type="button"
                        onClick={() => deleteMsg.mutate(m.id)}
                        className="text-rose-400 hover:underline"
                      >
                        Delete
                      </button>
                    </>
                  )}
                </div>
              )}
            </div>
          )
        })}

        {!query.isLoading && orderedMessages.length === 0 && (
          <p className="text-xs text-slate-400">No messages yet. Say hello!</p>
        )}
      </div>

      <form onSubmit={handleSend} className="ph-no-capture border-t border-slate-800 p-3 space-y-2">
        {replyTo && (
          <div className="flex items-center justify-between rounded border border-slate-800 bg-slate-900 px-2.5 py-1 text-xs">
            <span className="truncate">Replying to @{replyTo.sender_username || 'user'}</span>
            <button type="button" onClick={() => setReplyTo(null)} className="text-slate-400">
              Cancel
            </button>
          </div>
        )}
        {send.error && (
          <p className="text-xs text-rose-400">
            {send.error instanceof ApiError ? send.error.message : 'Failed to send message'}
          </p>
        )}
        <div className="flex gap-2">
          <input
            type="text"
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            placeholder="Write a message..."
            maxLength={4000}
            className="flex-1 min-w-0 rounded border border-slate-700 bg-slate-900 px-3 py-2 text-sm"
          />
          <button
            type="submit"
            disabled={send.isPending || !draft.trim()}
            className="shrink-0 rounded border border-slate-600 bg-slate-800 px-4 py-2 text-sm disabled:opacity-50"
          >
            Send
          </button>
        </div>
      </form>
    </div>
  )
}
