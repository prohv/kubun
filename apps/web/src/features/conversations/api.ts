import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { apiRequest } from '../../lib/api'
import { trackEvent } from '../../lib/analytics'
import type {
  ConversationDetail,
  ConversationSummary,
  InvitationItem,
  MemberItem,
  PublicUser,
} from './types'

export const CONVERSATIONS_QUERY_KEY = ['conversations'] as const

export function useConversations() {
  return useQuery({
    queryKey: CONVERSATIONS_QUERY_KEY,
    queryFn: () => apiRequest<{ conversations: ConversationSummary[] }>('/conversations'),
  })
}

export function useLookupUsers(query: string) {
  const trimmed = query.trim()
  return useQuery({
    queryKey: ['users', 'lookup', trimmed],
    queryFn: () =>
      apiRequest<{ users: PublicUser[] }>(`/users/lookup?username=${encodeURIComponent(trimmed)}`),
    enabled: trimmed.length >= 2,
  })
}

export function useCreateDirectConversation() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (peerId: string) =>
      apiRequest<{ conversation: ConversationDetail }>('/conversations', {
        method: 'POST',
        body: JSON.stringify({ type: 'direct', peer_id: peerId }),
      }),
    onSuccess: () => {
      trackEvent('dm_started')
      void qc.invalidateQueries({ queryKey: CONVERSATIONS_QUERY_KEY })
    },
  })
}

export function useCreateGroupConversation() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (input: { name: string; member_ids: string[] }) =>
      apiRequest<{ conversation: ConversationDetail }>('/conversations', {
        method: 'POST',
        body: JSON.stringify({ type: 'group', ...input }),
      }),
    onSuccess: () => {
      trackEvent('group_created')
      void qc.invalidateQueries({ queryKey: CONVERSATIONS_QUERY_KEY })
    },
  })
}

export function useConversationMembers(conversationId: string | null) {
  return useQuery({
    queryKey: ['conversations', conversationId, 'members'],
    queryFn: () => apiRequest<{ members: MemberItem[] }>(`/conversations/${conversationId}/members`),
    enabled: Boolean(conversationId),
  })
}

export function useAddGroupMember(conversationId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (userId: string) =>
      apiRequest<void>(`/conversations/${conversationId}/members`, {
        method: 'POST',
        body: JSON.stringify({ user_id: userId }),
      }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['conversations', conversationId, 'members'] })
    },
  })
}

export function useUpdateMemberRole(conversationId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ userId, role }: { userId: string; role: 'owner' | 'admin' | 'member' }) =>
      apiRequest<void>(`/conversations/${conversationId}/members/${userId}`, {
        method: 'PATCH',
        body: JSON.stringify({ role }),
      }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['conversations', conversationId, 'members'] })
    },
  })
}

export function useRemoveGroupMember(conversationId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (userId: string) =>
      apiRequest<void>(`/conversations/${conversationId}/members/${userId}`, {
        method: 'DELETE',
      }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['conversations', conversationId, 'members'] })
    },
  })
}

export function useLeaveGroup() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (conversationId: string) =>
      apiRequest<void>(`/conversations/${conversationId}/leave`, { method: 'POST' }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: CONVERSATIONS_QUERY_KEY })
    },
  })
}

export function useInvitations(conversationId: string | null, enabled: boolean) {
  return useQuery({
    queryKey: ['conversations', conversationId, 'invitations'],
    queryFn: () =>
      apiRequest<{ invitations: InvitationItem[] }>(`/conversations/${conversationId}/invitations`),
    enabled: Boolean(conversationId) && enabled,
  })
}

export function useCreateInvitation(conversationId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (input?: { expires_in_hours?: number; max_uses?: number }) =>
      apiRequest<{ invitation: InvitationItem }>(`/conversations/${conversationId}/invitations`, {
        method: 'POST',
        body: input ? JSON.stringify(input) : undefined,
      }),
    onSuccess: () => {
      trackEvent('invite_created')
      void qc.invalidateQueries({ queryKey: ['conversations', conversationId, 'invitations'] })
    },
  })
}

export function useRevokeInvitation(conversationId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (invitationId: string) =>
      apiRequest<void>(`/invitations/${invitationId}/revoke`, { method: 'POST' }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ['conversations', conversationId, 'invitations'] })
    },
  })
}

export function useJoinInvitation() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (token: string) =>
      apiRequest<{ conversation_id: string; already_member: boolean }>('/invitations/join', {
        method: 'POST',
        body: JSON.stringify({ token }),
      }),
    onSuccess: () => {
      trackEvent('invite_joined')
      void qc.invalidateQueries({ queryKey: CONVERSATIONS_QUERY_KEY })
    },
  })
}
