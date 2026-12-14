export interface E2EEDevice {
  id: string
  device_label: string
  identity_pub_key: string
  created_at: string
  last_seen_at: string
}

export interface ClaimedKeyPackage {
  id: string
  user_id: string
  device_id: string
  key_package: string
}

export interface E2EECommit {
  id: string
  conversation_id: string
  sender_device_id: string
  epoch: number
  commit_payload: string
  welcome_payload?: string
  created_at: string
}

export interface ConversationE2EEState {
  conversation_id: string
  encryption_mode: string
  current_epoch: number
  commits: E2EECommit[]
}

export interface LocalDeviceRecord {
  deviceId: string
  userId: string
  identityPubKeyB64: string
  signaturePrivateKeyB64: string
  signaturePublicKeyB64: string
}

export interface LocalKeyPackageRecord {
  refB64: string
  publicB64: string
  privateB64: string
}
