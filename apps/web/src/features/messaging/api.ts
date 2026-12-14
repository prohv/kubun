import {
  type InfiniteData,
  type QueryClient,
  useInfiniteQuery,
  useMutation,
  useQueryClient,
} from '@tanstack/react-query'
import { apiRequest } from '../../lib/api'
import { trackEvent } from '../../lib/analytics'
import { CONVERSATIONS_QUERY_KEY } from '../conversations/api'
import type { ConversationSummary } from '../conversations/types'
import type { MessageItem, MessagesPage } from './types'

export const messagesQueryKey = (conversationId: string) =>
  ['conversations', conversationId, 'messages'] as const

/** Inserts or updates a message in the infinite query cache without duplicates. */
export function upsertMessageInCache(qc: QueryClient, msg: MessageItem): void {
  qc.setQueryData<InfiniteData<MessagesPage>>(messagesQueryKey(msg.conversation_id), (old) => {
    if (!old) return old
    let found = false
    const pages = old.pages.map((page) => ({
      ...page,
      messages: page.messages.map((m) => {
        if (m.id === msg.id) {
          found = true
          return msg
        }
        return m
      }),
    }))
    if (!found && pages.length > 0) {
      pages[0] = {
        ...pages[0],
        messages: [msg, ...pages[0].messages],
      }
    }
    return { ...old, pages }
  })
}

export function useMessagesInfinite(conversationId: string) {
  return useInfiniteQuery({
    queryKey: messagesQueryKey(conversationId),
    initialPageParam: 0,
    queryFn: ({ pageParam }) => {
      const qs = pageParam > 0 ? `?before_seq=${pageParam}` : ''
      return apiRequest<MessagesPage>(`/conversations/${conversationId}/messages${qs}`)
    },
    getNextPageParam: (lastPage) => lastPage.next_before_seq ?? undefined,
  })
}

export function useSendMessage(conversationId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (input: {
      body: string
      reply_to_message_id?: string
      encryption_mode?: 'server_managed' | 'e2ee'
      e2ee_epoch?: number
      sender_device_id?: string
    }) =>
      apiRequest<{ message: MessageItem }>(`/conversations/${conversationId}/messages`, {
        method: 'POST',
        body: JSON.stringify(input),
      }),
    onSuccess: (res) => {
      trackEvent('message_sent')
      upsertMessageInCache(qc, res.message)
      void qc.invalidateQueries({ queryKey: CONVERSATIONS_QUERY_KEY })
    },
  })
}

export function useEditMessage(conversationId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ messageId, body }: { messageId: string; body: string }) =>
      apiRequest<{ message: MessageItem }>(`/messages/${messageId}`, {
        method: 'PATCH',
        body: JSON.stringify({ body }),
      }),
    onSuccess: (res) => {
      upsertMessageInCache(qc, res.message)
    },
    onError: () => {
      void qc.invalidateQueries({ queryKey: messagesQueryKey(conversationId) })
    },
  })
}

export function useDeleteMessage(conversationId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (messageId: string) =>
      apiRequest<{ message: MessageItem }>(`/messages/${messageId}`, {
        method: 'DELETE',
      }),
    onSuccess: (res) => {
      upsertMessageInCache(qc, res.message)
    },
    onError: () => {
      void qc.invalidateQueries({ queryKey: messagesQueryKey(conversationId) })
    },
  })
}

export function useMarkAsRead(conversationId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (messageId?: string) =>
      apiRequest<{ unread_count: number }>(`/conversations/${conversationId}/read`, {
        method: 'POST',
        body: messageId ? JSON.stringify({ message_id: messageId }) : undefined,
      }),
    onSuccess: (res) => {
      qc.setQueryData<{ conversations: ConversationSummary[] }>(CONVERSATIONS_QUERY_KEY, (old) => {
        if (!old) return old
        return {
          conversations: old.conversations.map((c) =>
            c.id === conversationId ? { ...c, unread_count: res.unread_count } : c,
          ),
        }
      })
    },
  })
}
