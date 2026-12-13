export interface MessageItem {
  id: string
  conversation_id: string
  sender_id: string
  sender_username?: string
  sender_display_name?: string
  sender_avatar_url?: string
  sequence_number: number
  message_type: string
  body: string
  reply_to_message_id?: string
  created_at: string
  edited_at?: string
  deleted_at?: string
}

export interface MessagesPage {
  messages: MessageItem[]
  next_before_seq: number | null
}

export interface WSEvent {
  type: 'message.created' | 'message.updated' | 'message.deleted'
  payload: MessageItem
}
