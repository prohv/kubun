import { base64ToBytes, bytesToBase64 } from 'ts-mls'
import type { LocalDeviceRecord, LocalKeyPackageRecord } from './types'

const DB_NAME = 'kubun_e2ee_v1'
const DB_VERSION = 1
const STORE_META = 'meta'
const STORE_KPS = 'key_packages'
const STORE_GROUPS = 'groups'

const PBKDF2_ITERATIONS = 310_000

const memoryMeta = new Map<string, unknown>()
const memoryKps = new Map<string, LocalKeyPackageRecord>()
const memoryGroups = new Map<string, string>()

function hasIndexedDB(): boolean {
  return typeof indexedDB !== 'undefined'
}

function openDB(): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    const req = indexedDB.open(DB_NAME, DB_VERSION)
    req.onupgradeneeded = () => {
      const db = req.result
      if (!db.objectStoreNames.contains(STORE_META)) db.createObjectStore(STORE_META)
      if (!db.objectStoreNames.contains(STORE_KPS)) db.createObjectStore(STORE_KPS)
      if (!db.objectStoreNames.contains(STORE_GROUPS)) db.createObjectStore(STORE_GROUPS)
    }
    req.onsuccess = () => resolve(req.result)
    req.onerror = () => reject(req.error)
  })
}

async function idbGet<T>(storeName: string, key: string): Promise<T | undefined> {
  const db = await openDB()
  return new Promise((resolve, reject) => {
    const tx = db.transaction(storeName, 'readonly')
    const req = tx.objectStore(storeName).get(key)
    req.onsuccess = () => resolve(req.result as T | undefined)
    req.onerror = () => reject(req.error)
  })
}

async function idbPut<T>(storeName: string, key: string, value: T): Promise<void> {
  const db = await openDB()
  return new Promise((resolve, reject) => {
    const tx = db.transaction(storeName, 'readwrite')
    tx.objectStore(storeName).put(value, key)
    tx.oncomplete = () => resolve()
    tx.onerror = () => reject(tx.error)
  })
}

async function idbGetAll<T>(storeName: string): Promise<Array<[string, T]>> {
  const db = await openDB()
  return new Promise((resolve, reject) => {
    const tx = db.transaction(storeName, 'readonly')
    const store = tx.objectStore(storeName)
    const keysReq = store.getAllKeys()
    const valsReq = store.getAll()
    tx.oncomplete = () => {
      const out: Array<[string, T]> = []
      const keys = keysReq.result as string[]
      const vals = valsReq.result as T[]
      for (let i = 0; i < keys.length; i++) {
        out.push([keys[i], vals[i]])
      }
      resolve(out)
    }
    tx.onerror = () => reject(tx.error)
  })
}

export async function getLocalDevice(userId: string): Promise<LocalDeviceRecord | undefined> {
  const key = `device:${userId}`
  if (!hasIndexedDB()) return memoryMeta.get(key) as LocalDeviceRecord | undefined
  return idbGet<LocalDeviceRecord>(STORE_META, key)
}

export async function saveLocalDevice(rec: LocalDeviceRecord): Promise<void> {
  const key = `device:${rec.userId}`
  if (!hasIndexedDB()) {
    memoryMeta.set(key, rec)
    return
  }
  await idbPut(STORE_META, key, rec)
}

export async function saveKeyPackages(records: LocalKeyPackageRecord[]): Promise<void> {
  if (!hasIndexedDB()) {
    for (const r of records) memoryKps.set(r.refB64, r)
    return
  }
  const db = await openDB()
  await new Promise<void>((resolve, reject) => {
    const tx = db.transaction(STORE_KPS, 'readwrite')
    const store = tx.objectStore(STORE_KPS)
    for (const r of records) store.put(r, r.refB64)
    tx.oncomplete = () => resolve()
    tx.onerror = () => reject(tx.error)
  })
}

export async function getAllLocalKeyPackages(): Promise<LocalKeyPackageRecord[]> {
  if (!hasIndexedDB()) return Array.from(memoryKps.values())
  const rows = await idbGetAll<LocalKeyPackageRecord>(STORE_KPS)
  return rows.map(([, v]) => v)
}

export async function getGroupStateB64(conversationId: string): Promise<string | undefined> {
  if (!hasIndexedDB()) return memoryGroups.get(conversationId)
  return idbGet<string>(STORE_GROUPS, conversationId)
}

export async function saveGroupStateB64(conversationId: string, stateB64: string): Promise<void> {
  if (!hasIndexedDB()) {
    memoryGroups.set(conversationId, stateB64)
    return
  }
  await idbPut(STORE_GROUPS, conversationId, stateB64)
}

interface BackupBlob {
  v: 1
  salt: string
  iv: string
  ct: string
}

async function deriveBackupKey(passphrase: string, salt: Uint8Array): Promise<CryptoKey> {
  const enc = new TextEncoder()
  const baseKey = await crypto.subtle.importKey('raw', enc.encode(passphrase), 'PBKDF2', false, ['deriveKey'])
  return crypto.subtle.deriveKey(
    { name: 'PBKDF2', salt: salt as BufferSource, iterations: PBKDF2_ITERATIONS, hash: 'SHA-256' },
    baseKey,
    { name: 'AES-GCM', length: 256 },
    false,
    ['encrypt', 'decrypt']
  )
}

export async function exportEncryptedBackup(userId: string, passphrase: string): Promise<string> {
  if (passphrase.length < 8) {
    throw new Error('Backup passphrase must be at least 8 characters')
  }
  const device = await getLocalDevice(userId)
  if (!device) throw new Error('No local E2EE device found to back up')

  const keyPackages = await getAllLocalKeyPackages()
  const groups = hasIndexedDB()
    ? await idbGetAll<string>(STORE_GROUPS)
    : Array.from(memoryGroups.entries())

  const plaintext = new TextEncoder().encode(JSON.stringify({ device, keyPackages, groups }))
  const salt = crypto.getRandomValues(new Uint8Array(16))
  const iv = crypto.getRandomValues(new Uint8Array(12))
  const key = await deriveBackupKey(passphrase, salt)
  const ct = new Uint8Array(await crypto.subtle.encrypt({ name: 'AES-GCM', iv }, key, plaintext))

  const blob: BackupBlob = {
    v: 1,
    salt: bytesToBase64(salt),
    iv: bytesToBase64(iv),
    ct: bytesToBase64(ct),
  }
  return JSON.stringify(blob)
}

export async function importEncryptedBackup(rawBackup: string, passphrase: string): Promise<LocalDeviceRecord> {
  const parsed = JSON.parse(rawBackup) as BackupBlob
  if (parsed.v !== 1 || !parsed.salt || !parsed.iv || !parsed.ct) {
    throw new Error('Invalid backup format')
  }
  const salt = base64ToBytes(parsed.salt)
  const iv = base64ToBytes(parsed.iv)
  const ct = base64ToBytes(parsed.ct)
  const key = await deriveBackupKey(passphrase, salt)

  const ptBuf = await crypto.subtle.decrypt({ name: 'AES-GCM', iv: iv as BufferSource }, key, ct as BufferSource)
  const data = JSON.parse(new TextDecoder().decode(ptBuf)) as {
    device: LocalDeviceRecord
    keyPackages: LocalKeyPackageRecord[]
    groups: Array<[string, string]>
  }

  await saveLocalDevice(data.device)
  if (data.keyPackages?.length) await saveKeyPackages(data.keyPackages)
  for (const [convId, stateB64] of data.groups ?? []) {
    await saveGroupStateB64(convId, stateB64)
  }
  return data.device
}
