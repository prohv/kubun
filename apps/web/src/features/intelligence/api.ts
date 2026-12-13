import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { apiRequest } from '../../lib/api'
import { CONVERSATIONS_QUERY_KEY } from '../conversations/api'
import type {
  AISettings,
  AIUsageSummary,
  CategoryItem,
  ConversationIntelligence,
  RefreshResponse,
} from './types'

export const CATEGORIES_QUERY_KEY = ['categories'] as const
export const GLOBAL_INTELLIGENCE_KEY = ['intelligence', 'global'] as const
export const AI_USAGE_QUERY_KEY = ['intelligence', 'usage'] as const

export const conversationIntelligenceKey = (id: string) => ['intelligence', 'conversation', id] as const
export const aiSettingsKey = (id: string) => ['ai-settings', id] as const

export function useCategories() {
  return useQuery({
    queryKey: CATEGORIES_QUERY_KEY,
    queryFn: () => apiRequest<{ categories: CategoryItem[] }>('/categories'),
  })
}

export function useCreateCategory() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: { name: string; color?: string; icon?: string }) =>
      apiRequest<{ category: CategoryItem }>('/categories', {
        method: 'POST',
        body: JSON.stringify(body),
      }),
    onSuccess: () => qc.invalidateQueries({ queryKey: CATEGORIES_QUERY_KEY }),
  })
}

export function useDeleteCategory() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) =>
      apiRequest<{ status: string }>(`/categories/${id}`, { method: 'DELETE' }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: CATEGORIES_QUERY_KEY })
      void qc.invalidateQueries({ queryKey: CONVERSATIONS_QUERY_KEY })
      void qc.invalidateQueries({ queryKey: GLOBAL_INTELLIGENCE_KEY })
    },
  })
}

export function useAssignConversationCategory(conversationId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (categoryId: string | null): Promise<unknown> => {
      if (!categoryId) {
        return apiRequest<{ status: string }>(`/conversations/${conversationId}/category`, {
          method: 'DELETE',
        })
      }
      return apiRequest<{ conversation_id: string; category_id: string }>(
        `/conversations/${conversationId}/category`,
        {
          method: 'PUT',
          body: JSON.stringify({ category_id: categoryId }),
        },
      )
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: CONVERSATIONS_QUERY_KEY })
      void qc.invalidateQueries({ queryKey: conversationIntelligenceKey(conversationId) })
      void qc.invalidateQueries({ queryKey: GLOBAL_INTELLIGENCE_KEY })
    },
  })
}

export function useAISettings(conversationId: string | null) {
  return useQuery({
    queryKey: aiSettingsKey(conversationId ?? ''),
    enabled: Boolean(conversationId),
    queryFn: () => apiRequest<{ ai_settings: AISettings }>(`/conversations/${conversationId}/ai-settings`),
  })
}

export function useToggleAISettings(conversationId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (aiEnabled: boolean) =>
      apiRequest<{ conversation_id: string; ai_enabled: boolean }>(
        `/conversations/${conversationId}/ai-settings`,
        {
          method: 'PATCH',
          body: JSON.stringify({ ai_enabled: aiEnabled }),
        },
      ),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: aiSettingsKey(conversationId) })
      void qc.invalidateQueries({ queryKey: CONVERSATIONS_QUERY_KEY })
      void qc.invalidateQueries({ queryKey: conversationIntelligenceKey(conversationId) })
      void qc.invalidateQueries({ queryKey: GLOBAL_INTELLIGENCE_KEY })
    },
  })
}

export function useRecordConsent(conversationId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (status: 'granted' | 'revoked') =>
      apiRequest<{ ai_settings: AISettings }>(`/conversations/${conversationId}/consent`, {
        method: 'POST',
        body: JSON.stringify({ status }),
      }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: aiSettingsKey(conversationId) })
      void qc.invalidateQueries({ queryKey: CONVERSATIONS_QUERY_KEY })
      void qc.invalidateQueries({ queryKey: conversationIntelligenceKey(conversationId) })
    },
  })
}

export function useGlobalIntelligence(categoryId: string | null) {
  const params = categoryId ? `?category_id=${encodeURIComponent(categoryId)}` : ''
  return useQuery({
    queryKey: [...GLOBAL_INTELLIGENCE_KEY, categoryId ?? 'all'],
    queryFn: () => apiRequest<{ items: ConversationIntelligence[] }>(`/intelligence/global${params}`),
  })
}

export function useConversationIntelligence(conversationId: string | null, pollIntervalMs: number | false = false) {
  return useQuery({
    queryKey: conversationIntelligenceKey(conversationId ?? ''),
    enabled: Boolean(conversationId),
    refetchInterval: pollIntervalMs,
    queryFn: () =>
      apiRequest<{ intelligence: ConversationIntelligence }>(`/conversations/${conversationId}/intelligence`),
  })
}

export function useRefreshIntelligence(conversationId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () =>
      apiRequest<RefreshResponse>(`/conversations/${conversationId}/intelligence/refresh`, {
        method: 'POST',
      }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: conversationIntelligenceKey(conversationId) })
      void qc.invalidateQueries({ queryKey: AI_USAGE_QUERY_KEY })
      void qc.invalidateQueries({ queryKey: GLOBAL_INTELLIGENCE_KEY })
    },
  })
}

export function useAIUsage() {
  return useQuery({
    queryKey: AI_USAGE_QUERY_KEY,
    queryFn: () => apiRequest<AIUsageSummary>('/intelligence/usage'),
  })
}
