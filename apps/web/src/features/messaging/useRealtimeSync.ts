import { useEffect } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { API_BASE_URL } from '../../lib/api'
import { CONVERSATIONS_QUERY_KEY } from '../conversations/api'
import { messagesQueryKey, upsertMessageInCache } from './api'
import type { WSEvent } from './types'

function buildWSUrl(): string {
  const apiUrl = new URL(API_BASE_URL, window.location.origin)
  const wsProto = apiUrl.protocol === 'https:' ? 'wss:' : 'ws:'
  return `${wsProto}//${apiUrl.host}/api/v1/ws`
}

/**
 * Maintains an authenticated WebSocket connection with exponential backoff reconnect
 * and reconciles incoming events into the TanStack Query cache.
 */
export function useRealtimeSync(userId: string | undefined): void {
  const qc = useQueryClient()

  useEffect(() => {
    if (!userId) return

    let closed = false
    let ws: WebSocket | null = null
    let timer: ReturnType<typeof setTimeout> | null = null
    let attempt = 0
    let hasConnectedOnce = false

    function connect() {
      if (closed) return
      ws = new WebSocket(buildWSUrl())

      ws.onopen = () => {
        attempt = 0
        if (hasConnectedOnce) {
          // Catch up from DB after any reconnect.
          void qc.invalidateQueries({ queryKey: CONVERSATIONS_QUERY_KEY })
          void qc.invalidateQueries({ queryKey: ['conversations'] })
        }
        hasConnectedOnce = true
      }

      ws.onmessage = (ev) => {
        try {
          const parsed = JSON.parse(String(ev.data)) as WSEvent
          if (
            parsed.type === 'message.created' ||
            parsed.type === 'message.updated' ||
            parsed.type === 'message.deleted'
          ) {
            upsertMessageInCache(qc, parsed.payload)
            void qc.invalidateQueries({ queryKey: CONVERSATIONS_QUERY_KEY })
            void qc.invalidateQueries({
              queryKey: messagesQueryKey(parsed.payload.conversation_id),
              refetchType: 'none',
            })
          } else if (
            parsed.type === 'conversation.intelligence_updated' ||
            parsed.type === 'conversation.ai_updated' ||
            parsed.type === 'conversation.consent_updated'
          ) {
            void qc.invalidateQueries({ queryKey: CONVERSATIONS_QUERY_KEY })
            void qc.invalidateQueries({
              queryKey: ['intelligence', 'conversation', parsed.payload.conversation_id],
            })
            void qc.invalidateQueries({ queryKey: ['ai-settings', parsed.payload.conversation_id] })
            void qc.invalidateQueries({ queryKey: ['intelligence', 'global'] })
          } else if (parsed.type === 'e2ee.commit') {
            void qc.invalidateQueries({ queryKey: ['e2ee', 'state', parsed.payload.conversation_id] })
            void qc.invalidateQueries({ queryKey: messagesQueryKey(parsed.payload.conversation_id) })
          }
        } catch {
          // Ignore malformed frames.
        }
      }

      ws.onclose = () => {
        if (closed) return
        const delayMs = Math.min(1000 * 2 ** attempt, 30_000)
        attempt += 1
        timer = setTimeout(connect, delayMs)
      }
    }

    connect()

    return () => {
      closed = true
      if (timer) clearTimeout(timer)
      ws?.close()
    }
  }, [qc, userId])
}
