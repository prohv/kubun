import { useEffect, useMemo, useState, type FormEvent } from 'react'
import { Check, Lock, Paperclip, Pencil, Reply, Send, Trash2, X } from 'lucide-react'
import { Avatar } from '../../components/Avatar'
import { ApiError } from '../../lib/api'
import { useConversationMembers } from '../conversations/api'
import { decryptMessageBody, encryptOutgoingMessage } from '../e2ee/api'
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
  encryptionMode?: string
}

function formatTime(iso: string): string {
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return ''
  return date.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })
}

export function MessageTimeline({
  conversationId,
  currentUserId,
  encryptionMode = 'server_managed',
}: Props) {
  const [draft, setDraft] = useState('')
  const [replyTo, setReplyTo] = useState<MessageItem | null>(null)
  const [editingId, setEditingId] = useState<string | null>(null)
  const [editDraft, setEditDraft] = useState('')
  const [encryptError, setEncryptError] = useState<string | null>(null)
  const [decryptedMap, setDecryptedMap] = useState<Record<string, string | null>>({})

  const query = useMessagesInfinite(conversationId)
  const membersQuery = useConversationMembers(encryptionMode === 'e2ee' ? conversationId : null)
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

  useEffect(() => {
    let cancelled = false
    const encrypted = orderedMessages.filter(
      (m) => m.encryption_mode === 'e2ee' && !m.deleted_at && decryptedMap[m.id] === undefined
    )
    if (encrypted.length === 0) return

    async function run() {
      const updates: Record<string, string | null> = {}
      for (const m of encrypted) {
        updates[m.id] = await decryptMessageBody(m.id, m.conversation_id, m.body, currentUserId)
      }
      if (!cancelled) {
        setDecryptedMap((prev) => ({ ...prev, ...updates }))
      }
    }
    void run()
    return () => {
      cancelled = true
    }
  }, [orderedMessages, currentUserId, decryptedMap])

  async function handleSend(e: FormEvent) {
    e.preventDefault()
    const body = draft.trim()
    if (!body) return
    setEncryptError(null)

    try {
      if (encryptionMode === 'e2ee') {
        const peerIds = (membersQuery.data?.members ?? []).map((m) => m.user_id)
        const payload = await encryptOutgoingMessage(conversationId, currentUserId, body, peerIds)
        send.mutate(
          { ...payload, reply_to_message_id: replyTo?.id },
          {
            onSuccess: () => {
              setDraft('')
              setReplyTo(null)
            },
          }
        )
        return
      }

      send.mutate(
        { body, reply_to_message_id: replyTo?.id },
        {
          onSuccess: () => {
            setDraft('')
            setReplyTo(null)
          },
        }
      )
    } catch (err) {
      setEncryptError(err instanceof Error ? err.message : 'Failed to encrypt message')
    }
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
    <div className="flex flex-1 min-h-0 flex-col bg-white dark:bg-[#131524]">
      <div className="ph-no-capture flex-1 overflow-y-auto px-4 md:px-7 py-5 space-y-4">
        {query.hasNextPage && (
          <div className="text-center">
            <button
              type="button"
              onClick={() => void query.fetchNextPage()}
              disabled={query.isFetchingNextPage}
              className="rounded-full bg-[#F4F5F9] dark:bg-[#1C1F33] px-4 py-1.5 text-xs font-medium text-slate-600 dark:text-slate-300 hover:bg-slate-200/70 dark:hover:bg-white/10 transition"
            >
              {query.isFetchingNextPage ? 'Loading...' : 'Load older messages'}
            </button>
          </div>
        )}

        {query.isLoading && (
          <p className="text-center text-xs text-slate-400">Loading messages...</p>
        )}

        {orderedMessages.length > 0 && (
          <div className="flex justify-center py-1">
            <span className="text-[11px] font-medium text-slate-400">Today</span>
          </div>
        )}

        {orderedMessages.map((m) => {
          const isMine = m.sender_id === currentUserId
          const isDeleted = Boolean(m.deleted_at)
          const isE2EE = m.encryption_mode === 'e2ee'
          const decryptedText = isE2EE && !isDeleted ? decryptedMap[m.id] : m.body
          const senderName = m.sender_display_name || (m.sender_username ? `@${m.sender_username}` : 'User')

          return (
            <div
              key={m.id}
              className={`group flex flex-col ${isMine ? 'items-end' : 'items-start'}`}
            >
              {m.reply_to_message_id && (
                <p className="mb-1 px-2 text-[11px] font-medium text-slate-400">
                  Replying to a previous message
                </p>
              )}

              <div
                className={`flex items-center gap-2.5 max-w-[85%] md:max-w-lg ${
                  isMine ? 'flex-row-reverse' : 'flex-row'
                }`}
              >
                {editingId === m.id ? (
                  <div className="flex items-center gap-2 rounded-2xl border border-slate-200 dark:border-white/10 bg-[#F4F5F9] dark:bg-[#1C1F33] p-2">
                    <input
                      type="text"
                      value={editDraft}
                      onChange={(e) => setEditDraft(e.target.value)}
                      className="min-w-[200px] bg-transparent px-2 py-1 text-[13.5px] focus:outline-none"
                    />
                    <button
                      type="button"
                      onClick={() => handleSaveEdit(m.id)}
                      className="rounded-xl bg-[#7C3AED] px-3 py-1 text-xs font-semibold text-white"
                    >
                      Save
                    </button>
                    <button
                      type="button"
                      onClick={() => setEditingId(null)}
                      className="rounded-xl px-2 py-1 text-xs text-slate-500 hover:text-slate-800 dark:hover:text-slate-200"
                    >
                      Cancel
                    </button>
                  </div>
                ) : (
                  <div
                    className={`rounded-2xl px-4 py-2.5 text-[13.5px] leading-[1.45] transition ${
                      isDeleted
                        ? 'border border-slate-200 dark:border-white/10 bg-transparent italic text-slate-400'
                        : isMine
                          ? 'rounded-br-md bg-[#7C3AED] text-white shadow-sm shadow-violet-600/20'
                          : 'rounded-bl-md bg-[#F4F5F9] dark:bg-[#202338] text-slate-800 dark:text-slate-100'
                    }`}
                  >
                    <p className="whitespace-pre-wrap break-words">
                      {isDeleted
                        ? '[deleted]'
                        : isE2EE
                          ? decryptedText === undefined
                            ? 'Decrypting...'
                            : decryptedText === null
                              ? '[Encrypted — key unavailable on this device]'
                              : decryptedText
                          : m.body}
                    </p>
                  </div>
                )}

                {!isDeleted && !isMine && (
                  <span className="hidden sm:inline-flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-[#7C3AED]/15 text-[#7C3AED] dark:text-violet-300">
                    <Check className="h-3 w-3" />
                  </span>
                )}
              </div>

              {/* Footer metadata + hover actions matching reference image */}
              <div
                className={`mt-1.5 flex items-center gap-2 text-[11px] text-slate-400 ${
                  isMine ? 'flex-row-reverse' : 'flex-row'
                }`}
              >
                <div className="flex items-center gap-1.5">
                  <Avatar name={senderName} src={m.sender_avatar_url} size="xs" />
                  <span className="font-medium text-slate-600 dark:text-slate-300">
                    {isMine ? 'You' : senderName}
                  </span>
                </div>
                <span>{formatTime(m.created_at) || `#${m.sequence_number}`}</span>
                {isE2EE && !isDeleted && (
                  <span title="End-to-end encrypted" className="inline-flex items-center text-emerald-600 dark:text-emerald-400">
                    <Lock className="h-3 w-3" />
                  </span>
                )}
                {m.edited_at && <span>(edited)</span>}

                {!isDeleted && editingId !== m.id && (
                  <div className="flex items-center gap-1.5 opacity-0 group-hover:opacity-100 focus-within:opacity-100 transition-opacity">
                    <button
                      type="button"
                      onClick={() => setReplyTo(m)}
                      title="Reply"
                      className="inline-flex items-center gap-0.5 hover:text-[#7C3AED] dark:hover:text-violet-300"
                    >
                      <Reply className="h-3 w-3" />
                      <span>Reply</span>
                    </button>
                    {isMine && (
                      <>
                        <button
                          type="button"
                          onClick={() => {
                            setEditingId(m.id)
                            setEditDraft(m.body)
                          }}
                          title="Edit"
                          className="inline-flex items-center gap-0.5 hover:text-[#7C3AED] dark:hover:text-violet-300"
                        >
                          <Pencil className="h-3 w-3" />
                          <span>Edit</span>
                        </button>
                        <button
                          type="button"
                          onClick={() => deleteMsg.mutate(m.id)}
                          title="Delete"
                          className="inline-flex items-center gap-0.5 text-rose-500 hover:text-rose-600"
                        >
                          <Trash2 className="h-3 w-3" />
                          <span>Delete</span>
                        </button>
                      </>
                    )}
                  </div>
                )}
              </div>
            </div>
          )
        })}

        {!query.isLoading && orderedMessages.length === 0 && (
          <p className="py-12 text-center text-xs text-slate-400">
            No messages yet. Say hello!
          </p>
        )}
      </div>

      {/* Bottom Floating Pill Composer */}
      <form
        onSubmit={(e) => void handleSend(e)}
        className="ph-no-capture border-t border-slate-100 dark:border-white/[0.07] px-4 md:px-7 py-3.5 space-y-2 bg-white dark:bg-[#131524]"
      >
        {replyTo && (
          <div className="flex items-center justify-between rounded-2xl bg-[#F4F5F9] dark:bg-[#1C1F33] px-3.5 py-1.5 text-xs">
            <span className="truncate text-slate-600 dark:text-slate-300">
              Replying to <strong className="font-semibold">@{replyTo.sender_username || 'user'}</strong>
            </span>
            <button
              type="button"
              onClick={() => setReplyTo(null)}
              aria-label="Cancel reply"
              className="text-slate-400 hover:text-slate-700 dark:hover:text-slate-200"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          </div>
        )}
        {(send.error || encryptError) && (
          <p className="text-xs text-rose-500">
            {encryptError || (send.error instanceof ApiError ? send.error.message : 'Failed to send message')}
          </p>
        )}
        <div className="flex items-center gap-2.5">
          <div className="flex flex-1 min-w-0 items-center gap-2 rounded-full bg-[#F4F5F9] dark:bg-[#1C1F33] px-4 py-2 ring-1 ring-transparent focus-within:ring-violet-500/40 transition">
            <Paperclip className="h-4 w-4 shrink-0 text-slate-400" />
            <input
              type="text"
              value={draft}
              onChange={(e) => setDraft(e.target.value)}
              placeholder="Type a message..."
              maxLength={4000}
              className="flex-1 min-w-0 bg-transparent text-[13.5px] text-slate-900 dark:text-slate-100 placeholder:text-slate-400 focus:outline-none"
            />
          </div>
          <button
            type="submit"
            disabled={send.isPending || !draft.trim()}
            aria-label="Send"
            className="inline-flex h-10 w-10 shrink-0 items-center justify-center rounded-full bg-[#7C3AED] text-white shadow-md shadow-violet-600/25 hover:bg-[#6D28D9] disabled:opacity-40 transition cursor-pointer"
          >
            <Send className="h-4 w-4" />
          </button>
        </div>
      </form>
    </div>
  )
}
