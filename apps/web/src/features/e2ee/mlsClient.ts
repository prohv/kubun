import {
  acceptAll,
  base64ToBytes,
  bytesToBase64,
  clientStateDecoder,
  clientStateEncoder,
  createApplicationMessage,
  createCommit,
  createGroup,
  defaultCapabilities,
  defaultCredentialTypes,
  defaultCryptoProvider,
  defaultLifetime,
  defaultProposalTypes,
  encode,
  generateKeyPackageWithKey,
  generateSignatureKeyPair,
  getCiphersuiteImpl,
  joinGroup,
  keyPackageDecoder,
  keyPackageEncoder,
  makeKeyPackageRef,
  mlsMessageDecoder,
  mlsMessageEncoder,
  privateKeyPackageDecoder,
  privateKeyPackageEncoder,
  processMessage,
  unsafeTestingAuthenticationService,
  wireformats,
  type CiphersuiteImpl,
  type ClientState,
  type Credential,
  type KeyPackage,
  type MlsContext,
  type PrivateKeyPackage,
  type Proposal,
} from 'ts-mls'
import type { LocalKeyPackageRecord } from './types'

const CIPHERSUITE_NAME = 'MLS_128_DHKEMP256_AES128GCM_SHA256_P256' as const

let csPromise: Promise<CiphersuiteImpl> | null = null

export async function getMlsContext(): Promise<MlsContext> {
  if (!csPromise) {
    csPromise = getCiphersuiteImpl(CIPHERSUITE_NAME, defaultCryptoProvider)
  }
  const cipherSuite = await csPromise
  return {
    cipherSuite,
    authService: unsafeTestingAuthenticationService,
  }
}

function makeBasicCredential(userId: string): Credential {
  return {
    credentialType: defaultCredentialTypes.basic,
    identity: new TextEncoder().encode(userId),
  }
}

export async function createIdentityAndKeyPackages(userId: string, count = 10): Promise<{
  identityPubKeyB64: string
  signaturePrivateKeyB64: string
  signaturePublicKeyB64: string
  keyPackages: LocalKeyPackageRecord[]
}> {
  const ctx = await getMlsContext()
  const sigPair = await generateSignatureKeyPair(ctx.cipherSuite)
  const credential = makeBasicCredential(userId)

  const keyPackages: LocalKeyPackageRecord[] = []
  for (let i = 0; i < count; i++) {
    const generated = await generateKeyPackageWithKey({
      cipherSuite: ctx.cipherSuite,
      credential,
      signatureKeyPair: sigPair,
      capabilities: defaultCapabilities(),
      lifetime: defaultLifetime(),
    })
    const ref = await makeKeyPackageRef(generated.publicPackage, ctx.cipherSuite.hash)
    keyPackages.push({
      refB64: bytesToBase64(ref),
      publicB64: bytesToBase64(encode(keyPackageEncoder, generated.publicPackage)),
      privateB64: bytesToBase64(encode(privateKeyPackageEncoder, generated.privatePackage)),
    })
  }

  return {
    identityPubKeyB64: bytesToBase64(sigPair.publicKey),
    signaturePrivateKeyB64: bytesToBase64(sigPair.signKey),
    signaturePublicKeyB64: bytesToBase64(sigPair.publicKey),
    keyPackages,
  }
}

export function encodeClientState(state: ClientState): string {
  return bytesToBase64(encode(clientStateEncoder, state))
}

export function decodeClientState(b64: string): ClientState {
  const [decoded] = clientStateDecoder(base64ToBytes(b64), 0) ?? []
  if (!decoded) throw new Error('Failed to decode MLS ClientState')
  return decoded
}

export async function initGroupState(conversationId: string, kpRecord: LocalKeyPackageRecord): Promise<ClientState> {
  const ctx = await getMlsContext()
  const [publicPkg] = keyPackageDecoder(base64ToBytes(kpRecord.publicB64), 0) ?? []
  const [privatePkg] = privateKeyPackageDecoder(base64ToBytes(kpRecord.privateB64), 0) ?? []
  if (!publicPkg || !privatePkg) throw new Error('Invalid local KeyPackage')

  return createGroup({
    context: ctx,
    groupId: new TextEncoder().encode(conversationId),
    keyPackage: publicPkg,
    privateKeyPackage: privatePkg,
  })
}

export async function addMembersCommit(
  state: ClientState,
  peerKeyPackagesB64: string[]
): Promise<{ newState: ClientState; commitB64: string; welcomeB64?: string }> {
  const ctx = await getMlsContext()
  const proposals: Proposal[] = peerKeyPackagesB64.map((b64) => {
    const [kp] = keyPackageDecoder(base64ToBytes(b64), 0) ?? []
    if (!kp) throw new Error('Invalid peer KeyPackage')
    return {
      proposalType: defaultProposalTypes.add,
      add: { keyPackage: kp },
    }
  })

  const res = await createCommit({
    context: ctx,
    state,
    extraProposals: proposals,
    ratchetTreeExtension: true,
  })

  const commitB64 = bytesToBase64(encode(mlsMessageEncoder, res.commit))
  const welcomeB64 = res.welcome ? bytesToBase64(encode(mlsMessageEncoder, res.welcome)) : undefined
  return { newState: res.newState, commitB64, welcomeB64 }
}

export async function removeMemberCommit(
  state: ClientState,
  leafIndex: number
): Promise<{ newState: ClientState; commitB64: string }> {
  const ctx = await getMlsContext()
  const res = await createCommit({
    context: ctx,
    state,
    extraProposals: [{ proposalType: defaultProposalTypes.remove, remove: { removed: leafIndex } }],
    ratchetTreeExtension: true,
  })
  return {
    newState: res.newState,
    commitB64: bytesToBase64(encode(mlsMessageEncoder, res.commit)),
  }
}

export async function joinFromWelcomeMessage(
  welcomeB64: string,
  localKeyPackages: LocalKeyPackageRecord[]
): Promise<ClientState> {
  const ctx = await getMlsContext()
  const [mlsMsg] = mlsMessageDecoder(base64ToBytes(welcomeB64), 0) ?? []
  if (!mlsMsg || mlsMsg.wireformat !== wireformats.mls_welcome) {
    throw new Error('Invalid MLS Welcome message')
  }

  for (const rec of localKeyPackages) {
    const [kp] = keyPackageDecoder(base64ToBytes(rec.publicB64), 0) ?? []
    const [priv] = privateKeyPackageDecoder(base64ToBytes(rec.privateB64), 0) ?? []
    if (!kp || !priv) continue
    try {
      return await joinGroup({
        context: ctx,
        welcome: mlsMsg.welcome,
        keyPackage: kp as KeyPackage,
        privateKeys: priv as PrivateKeyPackage,
      })
    } catch {
      // Try next local KeyPackage until the matching recipient secret succeeds.
    }
  }
  throw new Error('No matching local KeyPackage found for Welcome')
}

export async function applyCommitMessage(state: ClientState, commitB64: string): Promise<ClientState> {
  const ctx = await getMlsContext()
  const [mlsMsg] = mlsMessageDecoder(base64ToBytes(commitB64), 0) ?? []
  if (!mlsMsg || (mlsMsg.wireformat !== wireformats.mls_private_message && mlsMsg.wireformat !== wireformats.mls_public_message)) {
    throw new Error('Invalid MLS Commit message')
  }
  const res = await processMessage({
    context: ctx,
    state,
    message: mlsMsg,
    callback: acceptAll,
  })
  return res.newState
}

export async function encryptApplicationText(
  state: ClientState,
  plaintext: string
): Promise<{ newState: ClientState; ciphertextB64: string; epoch: number }> {
  const ctx = await getMlsContext()
  const res = await createApplicationMessage({
    context: ctx,
    state,
    message: new TextEncoder().encode(plaintext),
  })
  return {
    newState: res.newState,
    ciphertextB64: bytesToBase64(encode(mlsMessageEncoder, res.message)),
    epoch: Number(state.groupContext.epoch),
  }
}

export async function decryptApplicationText(
  state: ClientState,
  ciphertextB64: string
): Promise<{ newState: ClientState; plaintext: string }> {
  const ctx = await getMlsContext()
  const [mlsMsg] = mlsMessageDecoder(base64ToBytes(ciphertextB64), 0) ?? []
  if (!mlsMsg || (mlsMsg.wireformat !== wireformats.mls_private_message && mlsMsg.wireformat !== wireformats.mls_public_message)) {
    throw new Error('Invalid encrypted message envelope')
  }
  const res = await processMessage({
    context: ctx,
    state,
    message: mlsMsg,
    callback: acceptAll,
  })
  if (res.kind !== 'applicationMessage') {
    throw new Error('Expected MLS applicationMessage')
  }
  return {
    newState: res.newState,
    plaintext: new TextDecoder().decode(res.message),
  }
}
