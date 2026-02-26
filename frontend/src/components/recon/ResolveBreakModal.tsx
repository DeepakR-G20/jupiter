import { useState } from 'react';
import { X, CheckCircle, AlertTriangle } from 'lucide-react';
import clsx from 'clsx';
import type { Break } from '../../types/recon';

interface ResolveBreakModalProps {
  brk: Break;
  currentUser?: string;
  onResolve: (breakId: string, resolution: string, resolvedBy: string) => void;
  onClose: () => void;
  isSubmitting: boolean;
}

export default function ResolveBreakModal({
  brk,
  currentUser,
  onResolve,
  onClose,
  isSubmitting,
}: ResolveBreakModalProps) {
  const [resolution, setResolution] = useState('');
  const [resolvedBy, setResolvedBy] = useState(currentUser ?? '');

  const canSubmit = resolution.trim().length > 0 && resolvedBy.trim().length > 0;

  function handleSubmit(e: React.FormEvent) {
    e.preventDefault();
    if (!canSubmit) return;
    onResolve(brk.break_id, resolution.trim(), resolvedBy.trim());
  }

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center">
      {/* Backdrop */}
      <div
        className="absolute inset-0 bg-black/60 backdrop-blur-sm"
        onClick={onClose}
      />

      {/* Modal */}
      <div className="relative w-full max-w-lg rounded-lg border border-slate-700 bg-slate-900 shadow-2xl">
        {/* Header */}
        <div className="flex items-center justify-between border-b border-slate-800 px-6 py-4">
          <div className="flex items-center gap-2">
            <CheckCircle size={18} className="text-emerald-400" />
            <h2 className="text-lg font-semibold text-slate-100">
              Resolve Break
            </h2>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="rounded-md p-1 text-slate-500 transition-colors hover:bg-slate-800 hover:text-slate-300"
          >
            <X size={18} />
          </button>
        </div>

        {/* Break Summary */}
        <div className="border-b border-slate-800 px-6 py-4">
          <div className="rounded-md border border-slate-700 bg-slate-800/50 p-4">
            <div className="grid grid-cols-2 gap-3">
              <div>
                <p className="text-xs font-medium uppercase tracking-wider text-slate-500">
                  Instrument
                </p>
                <p className="mt-0.5 text-sm font-medium text-slate-200">
                  {brk.instrument_symbol}
                </p>
              </div>
              <div>
                <p className="text-xs font-medium uppercase tracking-wider text-slate-500">
                  Exchange
                </p>
                <p className="mt-0.5 text-sm font-medium text-slate-200">
                  {brk.exchange}
                </p>
              </div>
              <div>
                <p className="text-xs font-medium uppercase tracking-wider text-slate-500">
                  Break Type
                </p>
                <p className="mt-0.5 text-sm font-medium text-slate-200">
                  {brk.break_type}
                </p>
              </div>
              <div>
                <p className="text-xs font-medium uppercase tracking-wider text-slate-500">
                  Quantity Diff
                </p>
                <p
                  className={clsx(
                    'mt-0.5 text-sm font-bold tabular-nums',
                    brk.quantity_diff > 0
                      ? 'text-emerald-400'
                      : brk.quantity_diff < 0
                        ? 'text-red-400'
                        : 'text-slate-400',
                  )}
                >
                  {brk.quantity_diff > 0 ? '+' : ''}
                  {brk.quantity_diff.toLocaleString(undefined, {
                    minimumFractionDigits: 2,
                    maximumFractionDigits: 6,
                  })}
                </p>
              </div>
            </div>

            {/* Qty comparison */}
            <div className="mt-3 flex items-center gap-4">
              <div className="flex-1 rounded border border-slate-700 bg-slate-900 px-3 py-2 text-center">
                <p className="text-[10px] font-medium uppercase tracking-wider text-slate-500">
                  Internal Qty
                </p>
                <p className="text-sm font-semibold tabular-nums text-blue-400">
                  {brk.internal_quantity.toLocaleString(undefined, {
                    minimumFractionDigits: 2,
                    maximumFractionDigits: 6,
                  })}
                </p>
              </div>
              <AlertTriangle size={14} className="text-amber-400" />
              <div className="flex-1 rounded border border-slate-700 bg-slate-900 px-3 py-2 text-center">
                <p className="text-[10px] font-medium uppercase tracking-wider text-slate-500">
                  External Qty
                </p>
                <p className="text-sm font-semibold tabular-nums text-orange-400">
                  {brk.external_quantity.toLocaleString(undefined, {
                    minimumFractionDigits: 2,
                    maximumFractionDigits: 6,
                  })}
                </p>
              </div>
            </div>
          </div>
        </div>

        {/* Form */}
        <form onSubmit={handleSubmit} className="px-6 py-4">
          <div className="mb-4">
            <label
              htmlFor="resolution"
              className="mb-1.5 block text-sm font-medium text-slate-300"
            >
              Resolution
            </label>
            <textarea
              id="resolution"
              rows={3}
              value={resolution}
              onChange={(e) => setResolution(e.target.value)}
              placeholder="Describe how this break was resolved..."
              className="w-full rounded-md border border-slate-700 bg-slate-800 px-3 py-2 text-sm text-slate-200 placeholder-slate-500 focus:border-indigo-500 focus:outline-none focus:ring-1 focus:ring-indigo-500"
            />
          </div>

          <div className="mb-6">
            <label
              htmlFor="resolvedBy"
              className="mb-1.5 block text-sm font-medium text-slate-300"
            >
              Resolved By
            </label>
            <input
              id="resolvedBy"
              type="text"
              value={resolvedBy}
              onChange={(e) => setResolvedBy(e.target.value)}
              placeholder="Username"
              className="w-full rounded-md border border-slate-700 bg-slate-800 px-3 py-2 text-sm text-slate-200 placeholder-slate-500 focus:border-indigo-500 focus:outline-none focus:ring-1 focus:ring-indigo-500"
            />
          </div>

          {/* Actions */}
          <div className="flex items-center justify-end gap-3">
            <button
              type="button"
              onClick={onClose}
              className="rounded-md border border-slate-700 px-4 py-2 text-sm font-medium text-slate-300 transition-colors hover:bg-slate-800"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={!canSubmit || isSubmitting}
              className={clsx(
                'flex items-center gap-2 rounded-md px-4 py-2 text-sm font-medium transition-colors',
                canSubmit && !isSubmitting
                  ? 'bg-emerald-600 text-white hover:bg-emerald-500'
                  : 'cursor-not-allowed bg-slate-700 text-slate-500',
              )}
            >
              {isSubmitting ? (
                <>
                  <span className="h-4 w-4 animate-spin rounded-full border-2 border-white/30 border-t-white" />
                  Resolving...
                </>
              ) : (
                <>
                  <CheckCircle size={14} />
                  Resolve Break
                </>
              )}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}
