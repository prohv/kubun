import { describe, expect, it } from 'vitest'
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
  removeMemberCommit,
} from './mlsClient'
import { exportEncryptedBackup, importEncryptedBackup, saveLocalDevice } from './keystore'

describe('ts-mls E2EE client engine', () => {
  it('supports 2-party DM and 3-party group with forward secrecy on removal', async () => {
    const alice = await createIdentityAndKeyPackages('alice', 2)
    const bob = await createIdentityAndKeyPackages('bob', 2)
    const carol = await createIdentityAndKeyPackages('carol', 2)

    // Alice creates group and adds Bob
    let aliceState = await initGroupState('conv-1', alice.keyPackages[0])
    const addBob = await addMembersCommit(aliceState, [bob.keyPackages[0].publicB64])
    aliceState = addBob.newState
    expect(addBob.welcomeB64).toBeTruthy()

    let bobState = await joinFromWelcomeMessage(addBob.welcomeB64!, bob.keyPackages)

    // Alice encrypts -> Bob decrypts
    const enc1 = await encryptApplicationText(aliceState, 'secret dm hello')
    aliceState = enc1.newState
    const dec1 = await decryptApplicationText(bobState, enc1.ciphertextB64)
    bobState = dec1.newState
    expect(dec1.plaintext).toBe('secret dm hello')

    // Alice adds Carol -> Bob applies commit, Carol joins via Welcome
    const addCarol = await addMembersCommit(aliceState, [carol.keyPackages[0].publicB64])
    aliceState = addCarol.newState
    bobState = await applyCommitMessage(bobState, addCarol.commitB64)
    let carolState = await joinFromWelcomeMessage(addCarol.welcomeB64!, carol.keyPackages)

    // Bob sends message -> Carol decrypts
    const enc2 = await encryptApplicationText(bobState, 'welcome carol')
    bobState = enc2.newState
    const dec2 = await decryptApplicationText(carolState, enc2.ciphertextB64)
    carolState = dec2.newState
    expect(dec2.plaintext).toBe('welcome carol')

    // Alice removes Carol (leaf index 2) -> Bob applies commit
    const rmCarol = await removeMemberCommit(aliceState, 2)
    aliceState = rmCarol.newState
    bobState = await applyCommitMessage(bobState, rmCarol.commitB64)

    // Post-removal message: Bob can decrypt, Carol CANNOT
    const enc3 = await encryptApplicationText(aliceState, 'post-removal secret')
    aliceState = enc3.newState
    const dec3 = await decryptApplicationText(bobState, enc3.ciphertextB64)
    expect(dec3.plaintext).toBe('post-removal secret')
    await expect(decryptApplicationText(carolState, enc3.ciphertextB64)).rejects.toThrow()

    // ClientState serialization round-trip
    const encoded = encodeClientState(aliceState)
    const restored = decodeClientState(encoded)
    expect(restored.groupContext.epoch).toBe(aliceState.groupContext.epoch)
  })

  it('exports and restores passphrase-encrypted local key backup', async () => {
    await saveLocalDevice({
      deviceId: 'dev-1',
      userId: 'user-1',
      identityPubKeyB64: 'pub123',
      signaturePrivateKeyB64: 'priv123',
      signaturePublicKeyB64: 'pub123',
    })

    const blob = await exportEncryptedBackup('user-1', 'strong-passphrase-123')
    await expect(importEncryptedBackup(blob, 'wrong-passphrase')).rejects.toThrow()

    const restored = await importEncryptedBackup(blob, 'strong-passphrase-123')
    expect(restored.deviceId).toBe('dev-1')
  })
})
