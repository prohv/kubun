import { useState } from 'react'
import { Download, KeyRound, Upload, X } from 'lucide-react'
import { exportEncryptedBackup, importEncryptedBackup } from './keystore'

interface Props {
  userId: string
  onClose: () => void
}

export function KeyBackupModal({ userId, onClose }: Props) {
  const [passphrase, setPassphrase] = useState('')
  const [importBlob, setImportBlob] = useState('')
  const [status, setStatus] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)

  async function handleExport() {
    setError(null)
    setStatus(null)
    try {
      const json = await exportEncryptedBackup(userId, passphrase)
      const blob = new Blob([json], { type: 'application/json' })
      const url = URL.createObjectURL(blob)
      const a = document.createElement('a')
      a.href = url
      a.download = 'kubun-e2ee-backup.json'
      a.click()
      URL.revokeObjectURL(url)
      setStatus('Encrypted key backup downloaded.')
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to export backup')
    }
  }

  async function handleImport() {
    setError(null)
    setStatus(null)
    try {
      await importEncryptedBackup(importBlob.trim(), passphrase)
      setStatus('E2EE keys restored on this device.')
      setImportBlob('')
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to restore backup (check passphrase)')
    }
  }

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/60 p-4 backdrop-blur-xs">
      <div className="w-full max-w-md rounded-2xl border border-slate-200 dark:border-white/10 bg-white dark:bg-[#1A1C2E] p-5 shadow-2xl">
        <div className="flex items-center justify-between">
          <div className="flex items-center gap-2">
            <KeyRound className="h-4 w-4 text-[#7C3AED]" />
            <h3 className="text-sm font-semibold text-slate-900 dark:text-white">
              E2EE Key Backup &amp; Restore
            </h3>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="rounded-lg p-1 text-slate-400 hover:bg-slate-100 dark:hover:bg-white/10"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <p className="mt-2 text-xs text-slate-500 dark:text-slate-400">
          Your E2EE keys never leave this browser unencrypted. Export a passphrase-protected backup to
          restore encrypted chat history on another browser.
        </p>

        <div className="mt-4 space-y-3">
          <div>
            <label className="block text-[11px] font-medium text-slate-500 dark:text-slate-400">
              Backup Passphrase (min 8 chars)
            </label>
            <input
              type="password"
              value={passphrase}
              onChange={(e) => setPassphrase(e.target.value)}
              placeholder="Enter passphrase"
              className="mt-1 w-full rounded-xl border border-slate-200 dark:border-white/10 bg-slate-50 dark:bg-[#131524] px-3 py-2 text-xs text-slate-900 dark:text-white focus:outline-none focus:ring-2 focus:ring-[#7C3AED]/40"
            />
          </div>

          <button
            type="button"
            onClick={() => void handleExport()}
            disabled={passphrase.length < 8}
            className="inline-flex w-full items-center justify-center gap-2 rounded-xl bg-[#7C3AED] px-3 py-2 text-xs font-semibold text-white hover:bg-[#6D28D9] disabled:opacity-40 cursor-pointer"
          >
            <Download className="h-3.5 w-3.5" />
            <span>Export Encrypted Backup</span>
          </button>

          <div className="border-t border-slate-100 dark:border-white/10 pt-3">
            <label className="block text-[11px] font-medium text-slate-500 dark:text-slate-400">
              Restore from Backup JSON
            </label>
            <textarea
              rows={3}
              value={importBlob}
              onChange={(e) => setImportBlob(e.target.value)}
              placeholder='Paste {"v":1,...} backup JSON'
              className="mt-1 w-full rounded-xl border border-slate-200 dark:border-white/10 bg-slate-50 dark:bg-[#131524] px-3 py-2 text-xs text-slate-900 dark:text-white focus:outline-none focus:ring-2 focus:ring-[#7C3AED]/40"
            />
            <button
              type="button"
              onClick={() => void handleImport()}
              disabled={passphrase.length < 8 || !importBlob.trim()}
              className="mt-2 inline-flex w-full items-center justify-center gap-2 rounded-xl border border-slate-200 dark:border-white/15 px-3 py-2 text-xs font-semibold text-slate-700 dark:text-slate-200 hover:bg-slate-50 dark:hover:bg-white/5 disabled:opacity-40 cursor-pointer"
            >
              <Upload className="h-3.5 w-3.5" />
              <span>Restore Keys on This Device</span>
            </button>
          </div>

          {status && <p className="text-xs font-medium text-emerald-600 dark:text-emerald-400">{status}</p>}
          {error && <p className="text-xs font-medium text-rose-600 dark:text-rose-400">{error}</p>}
        </div>
      </div>
    </div>
  )
}
