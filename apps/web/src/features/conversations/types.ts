export interface PublicUser {
  id: string
  username: string
  display_name: string
  avatar_url: string
}

export interface ConversationSummary {
  id: string
  type: 'direct' | 'group'
  name: string
  avatar_url: string
  ai_enabled: boolean
  encryption_mode: string
  my_role: 'owner' | 'admin' | 'member'
  unread_count: number
  peer_username?: string
  peer_display_name?: string
  peer_avatar_url?: string
  category_id?: string | null
  category_name?: string
  updated_at: string
}

export interface ConversationDetail {
  id: string
  type: 'direct' | 'group'
  name: string
  avatar_url: string
  ai_enabled: boolean
  encryption_mode: string
  my_role?: 'owner' | 'admin' | 'member'
  updated_at: string
}

export interface MemberItem {
  user_id: string
  username: string
  display_name: string
  avatar_url: string
  role: 'owner' | 'admin' | 'member'
  joined_at: string
}

export interface InvitationItem {
  id: string
  conversation_id: string
  expires_at: string
  max_uses?: number
  use_count: number
  token?: string
}
