import { CalendarClock, CheckCircle2, HelpCircle, ListTodo, Sparkles } from 'lucide-react'
import type { IntelligencePayload } from './types'

export function SnapshotSections({ payload }: { payload: IntelligencePayload }) {
  return (
    <div className="space-y-4 text-[13px] leading-relaxed text-slate-700 dark:text-slate-200">
      {payload.summary && (
        <div className="rounded-2xl bg-[#F4F5F9] dark:bg-[#1C1F33] p-4">
          <div className="flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-wider text-slate-400">
            <Sparkles className="h-3.5 w-3.5 text-[#7C3AED] dark:text-violet-400" />
            <span>Summary</span>
          </div>
          <p className="mt-1.5 whitespace-pre-wrap text-[14px] leading-[1.55] text-slate-800 dark:text-slate-100">
            {payload.summary}
          </p>
        </div>
      )}

      {payload.decisions.length > 0 && (
        <div className="space-y-1.5">
          <p className="flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-wider text-slate-400">
            <CheckCircle2 className="h-3.5 w-3.5 text-emerald-500" />
            <span>Decisions</span>
          </p>
          <ul className="space-y-0.5 pl-1">
            {payload.decisions.map((d, i) => (
              <li key={i} className="flex items-start gap-2">
                <span className="mt-2 h-1.5 w-1.5 shrink-0 rounded-full bg-slate-400 dark:bg-slate-500" />
                <span>{d}</span>
              </li>
            ))}
          </ul>
        </div>
      )}

      {payload.action_items.length > 0 && (
        <div className="space-y-1.5">
          <p className="flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-wider text-slate-400">
            <ListTodo className="h-3.5 w-3.5 text-[#7C3AED] dark:text-violet-400" />
            <span>Action Items</span>
          </p>
          <ul className="space-y-1.5">
            {payload.action_items.map((item, i) => (
              <li
                key={i}
                className="rounded-xl border border-slate-100 dark:border-white/[0.07] bg-white dark:bg-[#181B2C] p-3 shadow-[0_1px_2px_rgba(15,23,42,0.03)]"
              >
                <p className="font-medium text-slate-800 dark:text-slate-100">{item.task}</p>
                <p className="mt-1 text-[11.5px] text-slate-400">
                  {item.assignee || 'Unassigned'}
                  {item.due_hint ? ` · ${item.due_hint}` : ''} ·{' '}
                  <span className="capitalize text-[#7C3AED] dark:text-violet-300">
                    {item.status}
                  </span>
                </p>
              </li>
            ))}
          </ul>
        </div>
      )}

      {payload.questions.length > 0 && (
        <div className="space-y-1.5">
          <p className="flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-wider text-slate-400">
            <HelpCircle className="h-3.5 w-3.5 text-amber-500" />
            <span>Open Questions</span>
          </p>
          <ul className="space-y-0.5 pl-1">
            {payload.questions.map((q, i) => (
              <li key={i} className="flex items-start gap-2">
                <span className="mt-2 h-1.5 w-1.5 shrink-0 rounded-full bg-slate-400 dark:bg-slate-500" />
                <span>{q}</span>
              </li>
            ))}
          </ul>
        </div>
      )}

      {payload.deadlines.length > 0 && (
        <div className="space-y-1.5">
          <p className="flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-wider text-slate-400">
            <CalendarClock className="h-3.5 w-3.5 text-rose-500" />
            <span>Deadlines</span>
          </p>
          <ul className="space-y-0.5 pl-1">
            {payload.deadlines.map((d, i) => (
              <li key={i} className="flex items-start gap-2">
                <span className="mt-2 h-1.5 w-1.5 shrink-0 rounded-full bg-slate-400 dark:bg-slate-500" />
                <span>{d}</span>
              </li>
            ))}
          </ul>
        </div>
      )}

      {payload.topics.length > 0 && (
        <div className="flex flex-wrap gap-1.5 pt-1">
          {payload.topics.map((t, i) => (
            <span
              key={i}
              className="rounded-full bg-[#F4F5F9] dark:bg-[#1C1F33] px-2.5 py-0.5 text-[11.5px] font-medium text-slate-600 dark:text-slate-300"
            >
              #{t}
            </span>
          ))}
        </div>
      )}
    </div>
  )
}
