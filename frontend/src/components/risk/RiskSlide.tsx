import { useCallback, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Loader2, BarChart3 } from 'lucide-react';
import clsx from 'clsx';
import { getRiskSlide } from '../../api/risk';
import { getBooks } from '../../api/books';
import type { RiskSlideResponse, RiskSlideBump } from '../../types';

function fmtNum(value: number, decimals = 2): string {
  return value.toLocaleString(undefined, {
    minimumFractionDigits: decimals,
    maximumFractionDigits: decimals,
  });
}

const GREEKS: {
  label: string;
  key: keyof Pick<RiskSlideBump, 'delta' | 'gamma' | 'vega' | 'theta' | 'pnl'>;
  decimals: number;
  prefix?: string;
}[] = [
  { label: 'Delta', key: 'delta', decimals: 4 },
  { label: 'Gamma', key: 'gamma', decimals: 6 },
  { label: 'Vega', key: 'vega', decimals: 2 },
  { label: 'Theta', key: 'theta', decimals: 2 },
  { label: 'P&L', key: 'pnl', decimals: 0, prefix: '$' },
];

export default function RiskSlide() {
  const [selectedBook, setSelectedBook] = useState<string>('all');
  const [stepPct, setStepPct] = useState(5);
  const [numSteps, setNumSteps] = useState(5);
  const [loading, setLoading] = useState(false);
  const [result, setResult] = useState<RiskSlideResponse | null>(null);
  const [error, setError] = useState<string | null>(null);

  const { data: books = [] } = useQuery({
    queryKey: ['books'],
    queryFn: getBooks,
  });

  const handleCompute = useCallback(async () => {
    setLoading(true);
    setError(null);
    setResult(null);
    try {
      const res = await getRiskSlide({
        book_id: selectedBook,
        step_pct: stepPct,
        num_steps: numSteps,
      });
      setResult(res);
    } catch (err: unknown) {
      setError(
        err instanceof Error ? err.message : 'Failed to compute risk slide',
      );
    } finally {
      setLoading(false);
    }
  }, [selectedBook, stepPct, numSteps]);

  return (
    <div className="flex flex-col gap-6">
      {/* Configuration */}
      <div className="rounded-lg border border-slate-800 bg-slate-900 p-6">
        <div className="mb-5 flex items-center gap-2">
          <BarChart3 size={18} className="text-cyan-400" />
          <h2 className="text-sm font-semibold text-slate-200">
            Risk Slide Configuration
          </h2>
        </div>

        <div className="grid grid-cols-1 gap-6 md:grid-cols-4">
          {/* Book */}
          <div>
            <label className="mb-1 block text-xs font-medium text-slate-400">
              Book
            </label>
            <select
              value={selectedBook}
              onChange={(e) => setSelectedBook(e.target.value)}
              className="w-full rounded-md border border-slate-700 bg-slate-800 px-3 py-2 text-sm text-slate-200 focus:border-indigo-500 focus:outline-none focus:ring-1 focus:ring-indigo-500"
            >
              <option value="all">All Books</option>
              {books.map((b) => (
                <option key={b.book_id} value={b.book_id}>
                  {b.book_name}
                </option>
              ))}
            </select>
          </div>

          {/* Step Size */}
          <div>
            <label className="mb-1 block text-xs font-medium text-slate-400">
              Step Size (%)
            </label>
            <input
              type="number"
              min={1}
              max={25}
              step={1}
              value={stepPct}
              onChange={(e) => setStepPct(parseInt(e.target.value) || 5)}
              className="w-full rounded-md border border-slate-700 bg-slate-800 px-3 py-2 text-sm tabular-nums text-slate-200 focus:border-indigo-500 focus:outline-none"
            />
          </div>

          {/* Steps Each Way */}
          <div>
            <label className="mb-1 block text-xs font-medium text-slate-400">
              Steps Each Way
            </label>
            <input
              type="number"
              min={1}
              max={10}
              step={1}
              value={numSteps}
              onChange={(e) => setNumSteps(parseInt(e.target.value) || 5)}
              className="w-full rounded-md border border-slate-700 bg-slate-800 px-3 py-2 text-sm tabular-nums text-slate-200 focus:border-indigo-500 focus:outline-none"
            />
          </div>

          {/* Compute Button */}
          <div className="flex items-end">
            <button
              type="button"
              onClick={handleCompute}
              disabled={loading}
              className="flex items-center gap-2 rounded-md bg-cyan-600 px-5 py-2.5 text-sm font-semibold text-white transition-colors hover:bg-cyan-500 disabled:cursor-not-allowed disabled:opacity-50"
            >
              {loading ? (
                <>
                  <Loader2 size={16} className="animate-spin" />
                  Computing...
                </>
              ) : (
                <>
                  <BarChart3 size={16} />
                  Compute Slide
                </>
              )}
            </button>
          </div>
        </div>
      </div>

      {/* Error */}
      {error && (
        <div className="rounded-md border border-red-800 bg-red-900/30 px-4 py-3 text-sm text-red-400">
          {error}
        </div>
      )}

      {/* Results Table */}
      {result && (
        <div className="rounded-lg border border-slate-800 bg-slate-900 p-6">
          <div className="mb-4 flex items-center justify-between">
            <h2 className="text-sm font-semibold text-slate-200">
              Spot Ladder
            </h2>
            <span className="text-xs text-slate-500">
              Computed at{' '}
              {new Date(result.computed_at).toLocaleTimeString()}
            </span>
          </div>

          <div className="overflow-x-auto">
            <table className="w-full text-xs">
              <thead>
                <tr>
                  <th className="sticky left-0 z-10 bg-slate-900 px-3 py-2 text-left text-slate-500">
                    Greek
                  </th>
                  {result.bumps.map((b) => (
                    <th
                      key={b.bump_pct}
                      className={clsx(
                        'min-w-[80px] px-3 py-2 text-center font-mono',
                        b.bump_pct === 0
                          ? 'bg-indigo-900/40 text-indigo-300 font-bold'
                          : 'text-slate-400',
                      )}
                    >
                      {b.bump_pct >= 0 ? '+' : ''}
                      {b.bump_pct}%
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {GREEKS.map(({ label, key, decimals, prefix }) => (
                  <tr key={key} className="border-t border-slate-800">
                    <td className="sticky left-0 z-10 bg-slate-900 px-3 py-2.5 font-medium text-slate-300">
                      {label}
                    </td>
                    {result.bumps.map((b) => {
                      const val = b[key];
                      return (
                        <td
                          key={b.bump_pct}
                          className={clsx(
                            'px-3 py-2.5 text-center font-mono tabular-nums',
                            b.bump_pct === 0 ? 'bg-indigo-900/20' : '',
                            val >= 0
                              ? 'text-emerald-400'
                              : 'text-red-400',
                          )}
                        >
                          {prefix ?? ''}
                          {fmtNum(val, decimals)}
                        </td>
                      );
                    })}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}

      {/* Empty State */}
      {!result && !error && !loading && (
        <div className="flex flex-col items-center justify-center rounded-lg border border-slate-800 bg-slate-900 py-16">
          <BarChart3 size={48} className="mb-3 text-slate-600" />
          <p className="text-sm text-slate-500">
            Configure the slide parameters and click Compute to see how
            portfolio Greeks change across spot levels
          </p>
        </div>
      )}
    </div>
  );
}
