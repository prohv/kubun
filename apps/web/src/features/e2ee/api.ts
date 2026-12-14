import { apiRequest } from '../../lib/api'
import {
  getAllLocalKeyPackages,
  getGroupStateB64,
  getLocalDevice,
  saveGroupStateB64,
  saveKeyPackages,
  saveLocalDevice,
} from './keystore'
import {
  addMembersCommit,
  applyCommitMessage,
  createIdentityAndKeyPackages,
  decodeClientState,
  decryptApplicationText,
  encodeClientState,
  encryptApplicationText,
  initGroupState,
  joinFromWelcomeMessage,
} from './mlsClient'
import type { ClaimedKeyPackage, ConversationE2EEState, E2EECommit, E2EEDevice } from './types'

// In-memory cache of decrypted plaintext by message ID so React re-renders never re-ratchet a ciphertext.
const decryptedMessageCache = new Map<string, string>()

export async function ensureDeviceRegistered(userId: string): Promise<string> {
  const existing = await getLocalDevice(userId)
  if (existing) return existing.deviceId

  const generated = await createIdentityAndKeyPackages(userId, 10)
  const res = await apiRequest<{ device: E2EEDevice }>('/e2ee/devices', {
    method: 'POST',
    body: JSON.stringify({
      device_label: navigator.userAgent.slice(0, 48) || 'Web Browser',
      identity_pub_key: generated.identityPubKeyB64,
      key_packages: generated.keyPackages.map((kp) => kp.publicB64),
    }),
  })

  await saveLocalDevice({
    deviceId: res.device.id,
    userId,
    identityPubKeyB64: generated.identityPubKeyB64,
    signaturePrivateKeyB64: generated.signaturePrivateKeyB64,
    signaturePublicKeyB64: generated.signaturePublicKeyB64,
  })
  await saveKeyPackages(generated.keyPackages)
  return res.device.id
}

export async function syncConversationMLS(
  conversationId: string,
  userId: string,
  peerUserIds: string[]
): Promise<{ deviceId: string; epoch: number }> {
  const deviceId = await ensureDeviceRegistered(userId)
  let stateB64 = await getGroupStateB64(conversationId)
  let state = stateB64 ? decodeClientState(stateB64) : null
  const localEpoch = state ? Number(state.groupContext.epoch) : 0

  const remote = await apiRequest<ConversationE2EEState>(
    `/conversations/${conversationId}/e2ee/state?since_epoch=${localEpoch}`
  )

  if (!state && remote.commits.length > 0) {
    const localKPs = await getAllLocalKeyPackages()
    for (let i = 0; i < remote.commits.length; i++) {
      const c = remote.commits[i]
      if (!c.welcome_payload) continue
      try {
        state = await joinFromWelcomeMessage(c.welcome_payload, localKPs)
        for (let j = i + 1; j < remote.commits.length; j++) {
          state = await applyCommitMessage(state, remote.commits[j].commit_payload)
        }
        break
      } catch {
        // Not addressed to this device's KeyPackage.
      }
    }
  } else if (state && remote.commits.length > 0) {
    for (const c of remote.commits) {
      if (c.epoch > Number(state.groupContext.epoch)) {
        state = await applyCommitMessage(state, c.commit_payload)
      }
    }
  }

  if (!state && remote.current_epoch === 0) {
    const localKPs = await getAllLocalKeyPackages()
    if (localKPs.length === 0) {
      throw new Error('No local E2EE KeyPackages available')
    }
    let candidate = await initGroupState(conversationId, localKPs[0])

    const claimedB64: string[] = []
    for (const peerId of peerUserIds) {
      if (peerId === userId) continue
      const res = await apiRequest<{ key_packages: ClaimedKeyPackage[] }>(
        `/e2ee/users/${peerId}/key-packages`
      )
      for (const kp of res.key_packages) {
        claimedB64.push(kp.key_package)
      }
    }

    if (claimedB64.length > 0) {
      const commitRes = await addMembersCommit(candidate, claimedB64)
      candidate = commitRes.newState
      try {
        await apiRequest<{ commit: E2EECommit }>(`/conversations/${conversationId}/e2ee/commits`, {
          method: 'POST',
          body: JSON.stringify({
            sender_device_id: deviceId,
            expected_epoch: 0,
            commit_payload: commitRes.commitB64,
            welcome_payload: commitRes.welcomeB64,
          }),
        })
      } catch {
        // If another member won epoch 1 concurrently, re-sync from server commits.
        return syncConversationMLS(conversationId, userId, peerUserIds)
      }
    }
    state = candidate
  }

  if (!state) {
    throw new Error('E2EE group state unavailable on this device')
  }

  stateB64 = encodeClientState(state)
  await saveGroupStateB64(conversationId, stateB64)
  return { deviceId, epoch: Number(state.groupContext.epoch) }
}

export async function encryptOutgoingMessage(
  conversationId: string,
  userId: string,
  plaintext: string,
  peerUserIds: string[]
): Promise<{
  body: string
  encryption_mode: 'e2ee'
  e2ee_epoch: number
  sender_device_id: string
}> {
  const { deviceId } = await syncConversationMLS(conversationId, userId, peerUserIds)
  const stateB64 = await getGroupStateB64(conversationId)
  if (!stateB64) throw new Error('Missing E2EE state')

  const state = decodeClientState(stateB64)
  const res = await encryptApplicationText(state, plaintext)
  await saveGroupStateB64(conversationId, encodeClientState(res.newState))
  return {
    body: res.ciphertextB64,
    encryption_mode: 'e2ee',
    e2ee_epoch: Math.max(res.epoch, 1),
    sender_device_id: deviceId,
  }
}

export async function decryptMessageBody(
  messageId: string,
  conversationId: string,
  ciphertextB64: string,
  userId: string
): Promise<string | null> {
  const cached = decryptedMessageCache.get(messageId)
  if (cached !== undefined) return cached

  try {
    await syncConversationMLS(conversationId, userId, [])
    const stateB64 = await getGroupStateB64(conversationId)
    if (!stateB64) return null

    const state = decodeClientState(stateB64)
    const res = await decryptApplicationText(state, ciphertextB64)
    await saveGroupStateB64(conversationId, encodeClientState(res.newState))
    decryptedMessageCache.set(messageId, res.plaintext)
    return res.plaintext
  } catch {
    return null
  }
}
