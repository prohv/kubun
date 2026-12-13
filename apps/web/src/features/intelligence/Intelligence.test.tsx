import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { vi } from 'vitest'
import type { ConversationSummary } from '../conversations/types'
import { ContextualIntelligencePanel } from './ContextualIntelligencePanel'
import { GlobalIntelligenceView } from './GlobalIntelligenceView'

const apiRequestMock = vi.fn()

vi.mock('../../lib/api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../lib/api')>()
  return {
    ...actual,
    apiRequest: (...args: unknown[]) => apiRequestMock(...args),
  }
})

function wrap(ui: React.ReactNode) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  return render(<QueryClientProvider client={client}>{ui}</QueryClientProvider>)
}

describe('Intelligence UI', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('renders GlobalIntelligenceView with category filter and usage quota', async () => {
    apiRequestMock.mockImplementation((path: string) => {
      if (path === '/categories') {
        return Promise.resolve({
          categories: [{ id: 'cat-1', name: 'Work', color: '', icon: '', is_default: true }],
        })
      }
      if (path === '/intelligence/usage') {
        return Promise.resolve({
          manual_refresh_used: 2,
          manual_refresh_limit: 10,
          manual_refresh_remaining: 8,
          total_tokens_24h: 350,
        })
      }
      if (path.startsWith('/intelligence/global')) {
        return Promise.resolve({
          items: [
            {
              conversation_id: 'conv-1',
              conversation_type: 'group',
              conversation_name: 'Eng Sync',
              ai_enabled: true,
              encryption_mode: 'server_managed',
              category_name: 'Work',
              latest_sequence: 12,
              last_processed_sequence: 10,
              pending_messages_count: 2,
              is_stale: true,
              processing_status: 'idle',
              snapshot: {
                id: 'snap-1',
                version: 1,
                source_sequence_start: 1,
                source_sequence_end: 10,
                generated_at: '2026-12-13T10:00:00Z',
                payload: {
                  summary: 'Shipped Slice 4 worker.',
                  decisions: ['Use SKIP LOCKED'],
                  action_items: [],
                  questions: [],
                  deadlines: [],
                  topics: ['backend'],
                },
              },
            },
          ],
        })
      }
      return Promise.resolve({})
    })

    const onSelect = vi.fn()
    wrap(<GlobalIntelligenceView onSelectConversation={onSelect} />)

    expect(await screen.findByText('Shipped Slice 4 worker.')).toBeInTheDocument()
    expect(screen.getByText(/8\/10 left/i)).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Work' }))
    await waitFor(() => {
      expect(apiRequestMock).toHaveBeenCalledWith('/intelligence/global?category_id=cat-1')
    })

    fireEvent.click(await screen.findByRole('button', { name: 'Open Chat' }))
    expect(onSelect).toHaveBeenCalledWith('conv-1')
  })

  it('renders ContextualIntelligencePanel with explicit Mark as Read and Refresh', async () => {
    const conv: ConversationSummary = {
      id: 'conv-1',
      type: 'group',
      name: 'Core',
      avatar_url: '',
      ai_enabled: true,
      encryption_mode: 'server_managed',
      my_role: 'owner',
      unread_count: 4,
      updated_at: '2026-12-13T10:00:00Z',
    }

    apiRequestMock.mockImplementation((path: string, init?: RequestInit) => {
      if (path === '/conversations/conv-1/intelligence') {
        return Promise.resolve({
          intelligence: {
            conversation_id: 'conv-1',
            conversation_type: 'group',
            conversation_name: 'Core',
            ai_enabled: true,
            encryption_mode: 'server_managed',
            latest_sequence: 15,
            last_processed_sequence: 10,
            pending_messages_count: 5,
            is_stale: true,
            processing_status: 'idle',
            snapshot: {
              id: 'snap-1',
              version: 1,
              source_sequence_start: 1,
              source_sequence_end: 10,
              generated_at: '2026-12-13T10:00:00Z',
              payload: {
                summary: 'Initial summary.',
                decisions: [],
                action_items: [],
                questions: [],
                deadlines: [],
                topics: [],
              },
            },
          },
        })
      }
      if (path === '/conversations/conv-1/ai-settings') {
        return Promise.resolve({
          ai_settings: {
            conversation_id: 'conv-1',
            type: 'group',
            ai_enabled: true,
            encryption_mode: 'server_managed',
            viewer_role: 'owner',
            viewer_consent_status: 'granted',
            active_member_count: 2,
            granted_member_count: 2,
            revoked_member_count: 0,
          },
        })
      }
      if (path === '/categories') {
        return Promise.resolve({ categories: [] })
      }
      if (path === '/intelligence/usage') {
        return Promise.resolve({
          manual_refresh_used: 1,
          manual_refresh_limit: 10,
          manual_refresh_remaining: 9,
          total_tokens_24h: 100,
        })
      }
      if (path === '/conversations/conv-1/read' && init?.method === 'POST') {
        return Promise.resolve({ last_read_sequence: 15 })
      }
      if (path === '/conversations/conv-1/intelligence/refresh' && init?.method === 'POST') {
        return Promise.resolve({ status: 'queued', quota_used: 2, quota_limit: 10, quota_remaining: 8 })
      }
      return Promise.resolve({})
    })

    wrap(<ContextualIntelligencePanel conversation={conv} onClose={vi.fn()} />)

    expect(await screen.findByText('Initial summary.')).toBeInTheDocument()

    // Opening intelligence never auto-marks read; user clicks Mark as Read explicitly.
    expect(apiRequestMock).not.toHaveBeenCalledWith('/conversations/conv-1/read', expect.anything())
    fireEvent.click(screen.getByRole('button', { name: 'Mark as Read' }))
    await waitFor(() => {
      expect(apiRequestMock).toHaveBeenCalledWith('/conversations/conv-1/read', expect.objectContaining({ method: 'POST' }))
    })

    fireEvent.click(screen.getByRole('button', { name: /5 new messages — Refresh/i }))
    await waitFor(() => {
      expect(apiRequestMock).toHaveBeenCalledWith('/conversations/conv-1/intelligence/refresh', expect.objectContaining({ method: 'POST' }))
    })
  })
})
