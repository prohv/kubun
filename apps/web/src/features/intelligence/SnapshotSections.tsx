import type { IntelligencePayload } from './types'

export function SnapshotSections({ payload }: { payload: IntelligencePayload }) {
  return (
    <div className="space-y-3 text-xs text-slate-200">
      {payload.summary && (
        <div>
          <p className="font-semibold text-slate-400">Summary</p>
          <p className="mt-0.5 whitespace-pre-wrap">{payload.summary}</p>
        </div>
      )}

      {payload.decisions.length > 0 && (
        <div>
          <p className="font-semibold text-slate-400">Decisions</p>
          <ul className="mt-0.5 list-disc pl-4 space-y-0.5">
            {payload.decisions.map((d, i) => (
              <li key={i}>{d}</li>
            ))}
          </ul>
        </div>
      )}

      {payload.action_items.length > 0 && (
        <div>
          <p className="font-semibold text-slate-400">Action Items</p>
          <ul className="mt-0.5 space-y-1">
            {payload.action_items.map((item, i) => (
              <li key={i} className="rounded border border-slate-800 p-1.5">
                <p>{item.task}</p>
                <p className="text-[11px] text-slate-400">
                  {item.assignee || 'Unassigned'}
                  {item.due_hint ? ` · ${item.due_hint}` : ''} · {item.status}
                </p>
              </li>
            ))}
          </ul>
        </div>
      )}

      {payload.questions.length > 0 && (
        <div>
          <p className="font-semibold text-slate-400">Open Questions</p>
          <ul className="mt-0.5 list-disc pl-4 space-y-0.5">
            {payload.questions.map((q, i) => (
              <li key={i}>{q}</li>
            ))}
          </ul>
        </div>
      )}

      {payload.deadlines.length > 0 && (
        <div>
          <p className="font-semibold text-slate-400">Deadlines</p>
          <ul className="mt-0.5 list-disc pl-4 space-y-0.5">
            {payload.deadlines.map((d, i) => (
              <li key={i}>{d}</li>
            ))}
          </ul>
        </div>
      )}

      {payload.topics.length > 0 && (
        <div className="flex flex-wrap gap-1 pt-1">
          {payload.topics.map((t, i) => (
            <span key={i} className="rounded border border-slate-700 px-1.5 py-0.5 text-[11px]">
              {t}
            </span>
          ))}
        </div>
      )}
    </div>
  )
}
