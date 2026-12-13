import { useEffect } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { apiRequest, ApiError } from '../../lib/api'
import { identifyUser, resetAnalytics, trackEvent } from '../../lib/analytics'
import type { SessionResponse } from './types'

export const SESSION_QUERY_KEY = ['auth', 'session'] as const

export function useSession() {
  const query = useQuery({
    queryKey: SESSION_QUERY_KEY,
    queryFn: async () => {
      try {
        return await apiRequest<SessionResponse>('/auth/session')
      } catch (err) {
        if (err instanceof ApiError && err.status === 401) {
          return null
        }
        throw err
      }
    },
    retry: false,
  })

  useEffect(() => {
    if (query.data?.user?.id) {
      identifyUser(query.data.user.id)
    }
  }, [query.data?.user?.id])

  return query
}

export function useSetUsername() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: (username: string) =>
      apiRequest<SessionResponse>('/users/username', {
        method: 'POST',
        body: JSON.stringify({ username }),
      }),
    onSuccess: (data) => {
      trackEvent('username_claimed')
      queryClient.setQueryData(SESSION_QUERY_KEY, data)
    },
  })
}

export function useLogout() {
  const queryClient = useQueryClient()

  return useMutation({
    mutationFn: () => apiRequest<void>('/auth/logout', { method: 'POST' }),
    onSuccess: () => {
      resetAnalytics()
      queryClient.setQueryData(SESSION_QUERY_KEY, null)
      queryClient.clear()
    },
  })
}
