import {
  AlertTriangle,
  Clock,
  CheckCircle,
  Tag,
  Hash,
  ArrowRight,
} from 'lucide-react';
import clsx from 'clsx';
import type { Break } from '../../types/recon';

function fmtNum(value: number, decimals = 2): string {
  return value.toLocaleString(undefined, {
    minimumFractionDigits: decimals,
    maximumFractionDigits: decimals,
  });
}

function fmtDate(iso: string): string {
  return new Date(iso).toLocaleString(undefined, {
    year: 'numeric',
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  });
}

function StatusBadge({ status }: { status: string }) {
  const styles: Record<string, string> = {
    open: 'bg-red-500/15 text-red-400 border-red-500/30',
    resolved: 'bg-emerald-500/15 text-emerald-400 border-emerald-500/30',
    acknowledged: 'bg-amber-500/15 text-amber-400 border-amber-500/30',
  };
  return (
    <span
      className={clsx(
        'inline-flex items-center gap-1 rounded-full border px-2.5 py-0.5 text-xs font-medium capitalize',
        styles[status] ?? 'bg-slate-500/15 text-slate-400 border-slate-500/30',
      )}
    >
      {status === 'open' && <AlertTriangle size={10} />}
      {status === 'resolved' && <CheckCircle size={10} />}
      {status === 'acknowledged' && <Clock size={10} />}
      {status}
    </span>
  );
}

interface BreakDetailProps {
  brk: Break;
}

export default function BreakDetail({ brk }: BreakDetailProps) {
  return (
    <div className="rounded-lg border border-slate-700 bg-slate-800/50 p-5">
      {/* Top Row: IDs & Status */}
      <div className="mb-5 flex flex-wrap items-start justify-between gap-3">
        <div className="flex flex-wrap items-center gap-3">
          <div className="flex items-center gap-1.5 text-xs text-slate-500">
            <Hash size={12} />
            <span className="font-mono text-slate-300">{brk.break_id}</span>
          </div>
          <div className="flex items-center gap-1.5 text-xs text-slate-500">
            <Tag size={12} />
            <span className="text-slate-400">{brk.break_type}</span>
          </div>
        </div>
        <StatusBadge status={brk.status} />
      </div>

      {/* Instrument & Exchange */}
      <div className="mb-5 grid grid-cols-2 gap-4 sm:grid-cols-4">
        <div>
          <p className="text-[10px] font-medium uppercase tracking-wider text-slate-500">
            Instrument
          </p>
          <p className="mt-0.5 text-sm font-semibold text-slate-100">
            {brk.instrument_symbol}
          </p>
        </div>
        <div>
          <p className="text-[10px] font-medium uppercase tracking-wider text-slate-500">
            Exchange
          </p>
          <p className="mt-0.5 text-sm font-medium text-slate-200">
            {brk.exchange}
          </p>
        </div>
        <div>
          <p className="text-[10px] font-medium uppercase tracking-wider text-slate-500">
            Run ID
          </p>
          <p className="mt-0.5 truncate font-mono text-xs text-slate-400">
            {brk.run_id}
          </p>
        </div>
        <div>
          <p className="text-[10px] font-medium uppercase tracking-wider text-slate-500">
            Detected At
          </p>
          <p className="mt-0.5 text-xs text-slate-400">
            {fmtDate(brk.detected_at)}
          </p>
        </div>
      </div>

      {/* Side-by-side comparison: Internal vs External */}
      <div className="mb-5">
        <h4 className="mb-2 text-xs font-semibold uppercase tracking-wider text-slate-500">
          Position Comparison
        </h4>
        <div className="grid grid-cols-[1fr,auto,1fr] items-stretch gap-0">
          {/* Internal */}
          <div className="rounded-l-lg border border-slate-700 bg-slate-900 p-4">
            <p className="mb-3 text-center text-xs font-bold uppercase tracking-wider text-blue-400">
              Internal (Jupiter)
            </p>
            <div className="space-y-2">
              <div className="flex items-center justify-between">
                <span className="text-xs text-slate-500">Quantity</span>
                <span className="font-mono text-sm font-semibold tabular-nums text-blue-400">
                  {fmtNum(brk.internal_quantity, 6)}
                </span>
              </div>
              <div className="flex items-center justify-between">
                <span className="text-xs text-slate-500">Price</span>
                <span className="font-mono text-sm tabular-nums text-slate-300">
                  {fmtNum(brk.internal_price, 2)}
                </span>
              </div>
            </div>
          </div>

          {/* Divider */}
          <div className="flex items-center justify-center border-y border-slate-700 bg-slate-850 px-3">
            <ArrowRight size={16} className="text-slate-600" />
          </div>

          {/* External */}
          <div className="rounded-r-lg border border-slate-700 bg-slate-900 p-4">
            <p className="mb-3 text-center text-xs font-bold uppercase tracking-wider text-orange-400">
              External ({brk.exchange})
            </p>
            <div className="space-y-2">
              <div className="flex items-center justify-between">
                <span className="text-xs text-slate-500">Quantity</span>
                <span className="font-mono text-sm font-semibold tabular-nums text-orange-400">
                  {fmtNum(brk.external_quantity, 6)}
                </span>
              </div>
              <div className="flex items-center justify-between">
                <span className="text-xs text-slate-500">Price</span>
                <span className="font-mono text-sm tabular-nums text-slate-300">
                  {fmtNum(brk.external_price, 2)}
                </span>
              </div>
            </div>
          </div>
        </div>

        {/* Diff row */}
        <div className="mt-2 flex items-center justify-center rounded-lg border border-slate-700 bg-slate-900/50 px-4 py-2">
          <span className="mr-2 text-xs text-slate-500">Quantity Diff:</span>
          <span
            className={clsx(
              'font-mono text-sm font-bold tabular-nums',
              brk.quantity_diff > 0
                ? 'text-emerald-400'
                : brk.quantity_diff < 0
                  ? 'text-red-400'
                  : 'text-slate-400',
            )}
          >
            {brk.quantity_diff > 0 ? '+' : ''}
            {fmtNum(brk.quantity_diff, 6)}
          </span>
        </div>
      </div>

      {/* Resolution Timeline */}
      {brk.status === 'resolved' && brk.resolved_at && (
        <div>
          <h4 className="mb-3 text-xs font-semibold uppercase tracking-wider text-slate-500">
            Resolution Timeline
          </h4>
          <div className="relative ml-3 border-l-2 border-slate-700 pl-5">
            {/* Detected */}
            <div className="relative mb-4">
              <div className="absolute -left-[1.6rem] top-0.5 h-3 w-3 rounded-full border-2 border-red-400 bg-slate-900" />
              <p className="text-xs font-medium text-red-400">
                Break Detected
              </p>
              <p className="text-xs text-slate-500">
                {fmtDate(brk.detected_at)}
              </p>
            </div>
            {/* Resolved */}
            <div className="relative">
              <div className="absolute -left-[1.6rem] top-0.5 h-3 w-3 rounded-full border-2 border-emerald-400 bg-slate-900" />
              <p className="text-xs font-medium text-emerald-400">Resolved</p>
              <p className="text-xs text-slate-500">
                {fmtDate(brk.resolved_at)}
              </p>
              {brk.resolved_by && (
                <p className="mt-0.5 text-xs text-slate-500">
                  By:{' '}
                  <span className="text-slate-300">{brk.resolved_by}</span>
                </p>
              )}
              {brk.resolution && (
                <p className="mt-1 rounded border border-slate-700 bg-slate-800 px-3 py-2 text-xs text-slate-300">
                  {brk.resolution}
                </p>
              )}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
