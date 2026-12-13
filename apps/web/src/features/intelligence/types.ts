export interface CategoryItem {
  id: string
  name: string
  color: string
  icon: string
  is_default: boolean
}

export interface AISettings {
  conversation_id: string
  type: 'direct' | 'group'
  ai_enabled: boolean
  encryption_mode: string
  viewer_role: 'owner' | 'admin' | 'member'
  viewer_consent_status: 'pending' | 'granted' | 'revoked'
  active_member_count: number
  granted_member_count: number
  revoked_member_count: number
}

export interface ActionItem {
  task: string
  assignee: string
  due_hint: string
  status: 'open' | 'done' | 'blocked'
}

export interface IntelligencePayload {
  summary: string
  decisions: string[]
  action_items: ActionItem[]
  questions: string[]
  deadlines: string[]
  topics: string[]
}

export interface IntelligenceSnapshot {
  id: string
  version: number
  source_sequence_start: number
  source_sequence_end: number
  generated_at: string
  payload: IntelligencePayload
}

export interface ConversationIntelligence {
  conversation_id: string
  conversation_type: 'direct' | 'group'
  conversation_name: string
  ai_enabled: boolean
  encryption_mode: string
  category_id?: string | null
  category_name?: string
  latest_sequence: number
  last_processed_sequence: number
  pending_messages_count: number
  is_stale: boolean
  processing_status: 'idle' | 'pending' | 'processing'
  last_successful_at?: string | null
  snapshot: IntelligenceSnapshot | null
}

export interface RefreshResponse {
  status: 'fresh' | 'queued'
  quota_used: number
  quota_limit: number
  quota_remaining: number
  intelligence?: ConversationIntelligence | null
}

export interface AIUsageSummary {
  manual_refresh_used: number
  manual_refresh_limit: number
  manual_refresh_remaining: number
  total_tokens_24h: number
}
