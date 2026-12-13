export interface AuthUser {
  id: string
  username: string
  display_name: string
  email: string
  avatar_url: string
  needs_username: boolean
}

export interface SessionResponse {
  user: AuthUser
}
