import {
  AtSign,
  KeyRound,
  Link2,
  LogOut,
  Mail,
  Moon,
  ShieldCheck,
  Sparkles,
  Sun,
  Users,
} from 'lucide-react'
import { Avatar } from '../../components/Avatar'
import type { Theme } from '../../lib/useTheme'
import type { AuthUser } from '../auth/types'
import { useLogout } from '../auth/useSession'
import { useAIUsage } from '../intelligence/api'

interface ProfileRailProps {
  user: AuthUser
  theme: Theme
  showGlobalIntel: boolean
  onToggleTheme: () => void
  onOpenGlobalIntel: () => void
  onOpenNewGroup: () => void
  onOpenJoinInvite: () => void
  onOpenKeyBackup: () => void
}

export function ProfileRail({
  user,
  theme,
  showGlobalIntel,
  onToggleTheme,
  onOpenGlobalIntel,
  onOpenNewGroup,
  onOpenJoinInvite,
  onOpenKeyBackup,
}: ProfileRailProps) {
  const logout = useLogout()
  const usage = useAIUsage()

  const displayName = user.display_name || user.username || 'Kubun User'
  const remaining = usage.data?.manual_refresh_remaining ?? 10
  const limit = usage.data?.manual_refresh_limit ?? 10

  return (
    <aside className="relative hidden md:flex h-full w-64 lg:w-[264px] shrink-0 flex-col justify-between overflow-hidden bg-[#17172A] dark:bg-[#0B0C16] px-5 py-6 text-white select-none">
      {/* Decorative subtle curved rings inspired by modern dark rail */}
      <svg
        aria-hidden="true"
        viewBox="0 0 260 420"
        className="pointer-events-none absolute -bottom-8 -left-10 h-[360px] w-[260px] opacity-[0.06]"
        fill="none"
      >
        <circle cx="80" cy="300" r="140" stroke="white" strokeWidth="1" />
        <circle cx="80" cy="300" r="190" stroke="white" strokeWidth="1" />
        <circle cx="80" cy="300" r="240" stroke="white" strokeWidth="1" />
      </svg>

      <div className="relative z-10 flex flex-col space-y-5 overflow-y-auto pr-0.5">
        {/* Profile Header */}
        <div className="flex flex-col items-center text-center pt-1">
          <div className="rounded-full p-1 ring-2 ring-violet-500/40 bg-white/5">
            <Avatar name={displayName} src={user.avatar_url} size="xl" />
          </div>
          <h1 className="mt-3 text-[15px] font-semibold tracking-[-0.015em] text-white">
            {displayName}
          </h1>
          <p className="mt-0.5 text-xs font-medium text-slate-400">@{user.username}</p>
        </div>

        {/* Account Metadata */}
        <div className="space-y-3 border-t border-white/10 pt-4 text-xs">
          <div className="flex items-start gap-3">
            <AtSign className="mt-0.5 h-3.5 w-3.5 shrink-0 text-slate-400" />
            <div className="min-w-0">
              <p className="truncate font-medium text-slate-200">{user.username}</p>
              <p className="text-[11px] text-slate-400/80">Username</p>
            </div>
          </div>
          {user.email && (
            <div className="flex items-start gap-3">
              <Mail className="mt-0.5 h-3.5 w-3.5 shrink-0 text-slate-400" />
              <div className="min-w-0">
                <p className="truncate font-medium text-slate-200">{user.email}</p>
                <p className="text-[11px] text-slate-400/80">Email</p>
              </div>
            </div>
          )}
          <div className="flex items-start gap-3">
            <ShieldCheck className="mt-0.5 h-3.5 w-3.5 shrink-0 text-slate-400" />
            <div className="min-w-0">
              <p className="truncate font-medium text-slate-200">AI Workspace</p>
              <p className="text-[11px] text-slate-400/80">Privacy First</p>
            </div>
          </div>
        </div>

        {/* Primary Navigation & Controls */}
        <nav aria-label="Workspace navigation" className="space-y-1 border-t border-white/10 pt-4">
          <button
            type="button"
            onClick={onOpenGlobalIntel}
            className={`flex w-full items-center gap-3 rounded-xl px-3 py-2.5 text-left text-[13px] font-medium transition ${
              showGlobalIntel
                ? 'bg-violet-600/20 text-violet-300 ring-1 ring-violet-500/30'
                : 'text-slate-300 hover:bg-white/[0.06] hover:text-white'
            }`}
          >
            <Sparkles className="h-4 w-4 shrink-0" />
            <span>Global Intelligence</span>
          </button>

          <button
            type="button"
            onClick={onOpenNewGroup}
            className="flex w-full items-center gap-3 rounded-xl px-3 py-2.5 text-left text-[13px] font-medium text-slate-300 hover:bg-white/[0.06] hover:text-white transition"
          >
            <Users className="h-4 w-4 shrink-0" />
            <span>New Group</span>
          </button>

          <button
            type="button"
            onClick={onOpenJoinInvite}
            className="flex w-full items-center gap-3 rounded-xl px-3 py-2.5 text-left text-[13px] font-medium text-slate-300 hover:bg-white/[0.06] hover:text-white transition"
          >
            <Link2 className="h-4 w-4 shrink-0" />
            <span>Join Invite</span>
          </button>

          <button
            type="button"
            onClick={onOpenKeyBackup}
            className="flex w-full items-center gap-3 rounded-xl px-3 py-2.5 text-left text-[13px] font-medium text-slate-300 hover:bg-white/[0.06] hover:text-white transition"
          >
            <KeyRound className="h-4 w-4 shrink-0" />
            <span>E2EE Key Backup</span>
          </button>

          <div className="flex w-full items-center justify-between rounded-xl px-3 py-2.5 text-[13px] font-medium text-slate-300">
            <span className="flex items-center gap-3">
              {theme === 'dark' ? (
                <Sun className="h-4 w-4 shrink-0 text-amber-300" />
              ) : (
                <Moon className="h-4 w-4 shrink-0" />
              )}
              <span>Dark Mode</span>
            </span>
            <button
              type="button"
              role="switch"
              aria-checked={theme === 'dark'}
              aria-label="Toggle dark mode"
              onClick={onToggleTheme}
              className={`relative inline-flex h-5 w-9 shrink-0 cursor-pointer items-center rounded-full transition-colors ${
                theme === 'dark' ? 'bg-[#7C3AED]' : 'bg-white/20'
              }`}
            >
              <span
                className={`inline-block h-3.5 w-3.5 transform rounded-full bg-white shadow transition-transform ${
                  theme === 'dark' ? 'translate-x-4.5' : 'translate-x-1'
                }`}
              />
            </button>
          </div>

          <button
            type="button"
            onClick={() => logout.mutate()}
            disabled={logout.isPending}
            className="flex w-full items-center gap-3 rounded-xl px-3 py-2.5 text-left text-[13px] font-medium text-slate-300 hover:bg-rose-500/10 hover:text-rose-300 transition disabled:opacity-50"
          >
            <LogOut className="h-4 w-4 shrink-0" />
            <span>Sign out</span>
          </button>
        </nav>
      </div>

      {/* Bottom Intelligence Quota Card (matching reference promo card) */}
      <div className="relative z-10 mt-4 rounded-2xl border border-white/10 bg-white/[0.06] p-4 backdrop-blur-sm">
        <p className="text-[13.5px] font-semibold tracking-tight text-white">Kubun Intelligence</p>
        <p className="mt-1 text-[11.5px] leading-relaxed text-slate-400">
          {remaining}/{limit} manual refreshes left today across AI-enabled chats.
        </p>
        <button
          type="button"
          onClick={onOpenGlobalIntel}
          className="mt-3 w-full rounded-xl bg-[#7C3AED] hover:bg-[#6D28D9] px-3 py-2 text-xs font-semibold text-white shadow-lg shadow-violet-600/25 transition cursor-pointer"
        >
          Open Insights
        </button>
      </div>
    </aside>
  )
}
