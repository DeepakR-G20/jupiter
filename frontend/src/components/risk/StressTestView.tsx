import { useCallback, useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Loader2, Zap } from 'lucide-react';
import clsx from 'clsx';
import { runStressTest } from '../../api/risk';
import { getBooks } from '../../api/books';
import type { StressTestResponse } from '../../types';

// ── Helpers ──

function fmtNum(value: number, decimals = 0): string {
  return value.toLocaleString(undefined, {
    minimumFractionDigits: decimals,
    maximumFractionDigits: decimals,
  });
}

function fmtPct(value: number): string {
  return `${value >= 0 ? '+' : ''}${(value * 100).toFixed(0)}%`;
}

/** Generate an array of evenly spaced numbers between min and max (inclusive) with the given step. */
function range(min: number, max: number, step: number): number[] {
  const result: number[] = [];
  for (let v = min; v <= max + step / 2; v += step) {
    result.push(parseFloat(v.toFixed(4)));
  }
  return result;
}

/** Map a P&L value to a bg color class. */
function pnlColor(value: number, maxAbs: number): string {
  if (maxAbs === 0) return 'bg-slate-800';
  const ratio = value / maxAbs; // -1 to 1
  if (ratio >= 0.6) return 'bg-emerald-800/80 text-emerald-200';
  if (ratio >= 0.3) return 'bg-emerald-900/60 text-emerald-300';
  if (ratio >= 0.05) return 'bg-emerald-900/30 text-emerald-400';
  if (ratio > -0.05) return 'bg-slate-800 text-slate-300';
  if (ratio > -0.3) return 'bg-red-900/30 text-red-400';
  if (ratio > -0.6) return 'bg-red-900/60 text-red-300';
  return 'bg-red-800/80 text-red-200';
}

// ── Main Component ──

export default function StressTestView() {
  const [selectedBook, setSelectedBook] = useState<string>('');
  const [spotMin, setSpotMin] = useState(-0.2);
  const [spotMax, setSpotMax] = useState(0.2);
  const [spotStep, setSpotStep] = useState(0.05);
  const [volMin, setVolMin] = useState(-0.1);
  const [volMax, setVolMax] = useState(0.1);
  const [volStep, setVolStep] = useState(0.05);
  const [loading, setLoading] = useState(false);
  const [result, setResult] = useState<StressTestResponse | null>(null);
  const [error, setError] = useState<string | null>(null);

  // Fetch books
  const { data: books = [] } = useQuery({
    queryKey: ['books'],
    queryFn: getBooks,
  });

  const spotShocks = useMemo(
    () => range(spotMin, spotMax, spotStep),
    [spotMin, spotMax, spotStep],
  );
  const volShocks = useMemo(
    () => range(volMin, volMax, volStep),
    [volMin, volMax, volStep],
  );

  const handleRun = useCallback(async () => {
    if (!selectedBook) return;
    setLoading(true);
    setError(null);
    setResult(null);
    try {
      const res = await runStressTest({
        book_id: selectedBook,
        spot_shocks: spotShocks,
        vol_shocks: volShocks,
      });
      setResult(res);
    } catch (err: unknown) {
      const msg =
        err instanceof Error ? err.message : 'Stress test failed';
      setError(msg);
    } finally {
      setLoading(false);
    }
  }, [selectedBook, spotShocks, volShocks]);

  // Build a lookup map for quick cell access
  const pnlMap = useMemo(() => {
    const map = new Map<string, number>();
    if (!result) return map;
    for (const cell of result.results) {
      map.set(`${cell.spot_shock}:${cell.vol_shock}`, cell.pnl);
    }
    return map;
  }, [result]);

  // Compute max absolute P&L for color scaling
  const maxAbsPnl = useMemo(() => {
    if (!result) return 0;
    let m = 0;
    for (const cell of result.results) {
      m = Math.max(m, Math.abs(cell.pnl));
    }
    return m;
  }, [result]);

  return (
    <div className="flex flex-col gap-6">
      {/* Configuration */}
      <div className="rounded-lg border border-slate-800 bg-slate-900 p-6">
        <div className="mb-5 flex items-center gap-2">
          <Zap size={18} className="text-amber-400" />
          <h2 className="text-sm font-semibold text-slate-200">
            Stress Test Configuration
          </h2>
        </div>

        <div className="grid grid-cols-1 gap-6 md:grid-cols-3">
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
              <option value="">Select a book</option>
              {books.map((b) => (
                <option key={b.book_id} value={b.book_id}>
                  {b.book_name}
                </option>
              ))}
            </select>
          </div>

          {/* Spot Shocks */}
          <div>
            <label className="mb-1 block text-xs font-medium text-slate-400">
              Spot Shock Range
            </label>
            <div className="flex items-center gap-2">
              <input
                type="number"
                step={0.05}
                value={spotMin}
                onChange={(e) => setSpotMin(parseFloat(e.target.value) || 0)}
                className="w-20 rounded-md border border-slate-700 bg-slate-800 px-2 py-2 text-sm tabular-nums text-slate-200 focus:border-indigo-500 focus:outline-none"
              />
              <span className="text-xs text-slate-500">to</span>
              <input
                type="number"
                step={0.05}
                value={spotMax}
                onChange={(e) => setSpotMax(parseFloat(e.target.value) || 0)}
                className="w-20 rounded-md border border-slate-700 bg-slate-800 px-2 py-2 text-sm tabular-nums text-slate-200 focus:border-indigo-500 focus:outline-none"
              />
              <span className="text-xs text-slate-500">step</span>
              <input
                type="number"
                step={0.01}
                value={spotStep}
                onChange={(e) =>
                  setSpotStep(parseFloat(e.target.value) || 0.05)
                }
                className="w-16 rounded-md border border-slate-700 bg-slate-800 px-2 py-2 text-sm tabular-nums text-slate-200 focus:border-indigo-500 focus:outline-none"
              />
            </div>
          </div>

          {/* Vol Shocks */}
          <div>
            <label className="mb-1 block text-xs font-medium text-slate-400">
              Vol Shock Range
            </label>
            <div className="flex items-center gap-2">
              <input
                type="number"
                step={0.05}
                value={volMin}
                onChange={(e) => setVolMin(parseFloat(e.target.value) || 0)}
                className="w-20 rounded-md border border-slate-700 bg-slate-800 px-2 py-2 text-sm tabular-nums text-slate-200 focus:border-indigo-500 focus:outline-none"
              />
              <span className="text-xs text-slate-500">to</span>
              <input
                type="number"
                step={0.05}
                value={volMax}
                onChange={(e) => setVolMax(parseFloat(e.target.value) || 0)}
                className="w-20 rounded-md border border-slate-700 bg-slate-800 px-2 py-2 text-sm tabular-nums text-slate-200 focus:border-indigo-500 focus:outline-none"
              />
              <span className="text-xs text-slate-500">step</span>
              <input
                type="number"
                step={0.01}
                value={volStep}
                onChange={(e) =>
                  setVolStep(parseFloat(e.target.value) || 0.05)
                }
                className="w-16 rounded-md border border-slate-700 bg-slate-800 px-2 py-2 text-sm tabular-nums text-slate-200 focus:border-indigo-500 focus:outline-none"
              />
            </div>
          </div>
        </div>

        <div className="mt-5">
          <button
            type="button"
            onClick={handleRun}
            disabled={loading || !selectedBook}
            className="flex items-center gap-2 rounded-md bg-amber-600 px-5 py-2.5 text-sm font-semibold text-white transition-colors hover:bg-amber-500 disabled:cursor-not-allowed disabled:opacity-50"
          >
            {loading ? (
              <>
                <Loader2 size={16} className="animate-spin" />
                Running...
              </>
            ) : (
              <>
                <Zap size={16} />
                Run Stress Test
              </>
            )}
          </button>
        </div>
      </div>

      {/* Error */}
      {error && (
        <div className="rounded-md border border-red-800 bg-red-900/30 px-4 py-3 text-sm text-red-400">
          {error}
        </div>
      )}

      {/* Results Heat Map */}
      {result && (
        <div className="rounded-lg border border-slate-800 bg-slate-900 p-6">
          <div className="mb-4 flex items-center justify-between">
            <h2 className="text-sm font-semibold text-slate-200">
              P&L Heat Map
            </h2>
            <span className="text-xs text-slate-500">
              Computed at{' '}
              {new Date(result.computed_at).toLocaleTimeString()}
            </span>
          </div>

          {/* Legend */}
          <div className="mb-4 flex items-center gap-3 text-xs text-slate-400">
            <span className="flex items-center gap-1">
              <span className="inline-block h-3 w-3 rounded bg-red-800/80" />
              Large Loss
            </span>
            <span className="flex items-center gap-1">
              <span className="inline-block h-3 w-3 rounded bg-slate-800" />
              Flat
            </span>
            <span className="flex items-center gap-1">
              <span className="inline-block h-3 w-3 rounded bg-emerald-800/80" />
              Large Gain
            </span>
          </div>

          <div className="overflow-x-auto">
            <table className="text-xs">
              <thead>
                <tr>
                  <th className="px-2 py-1.5 text-left text-slate-500">
                    Vol \ Spot
                  </th>
                  {result.spot_shocks.map((s) => (
                    <th
                      key={s}
                      className="min-w-[72px] px-2 py-1.5 text-center font-mono text-slate-400"
                    >
                      {fmtPct(s)}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {result.vol_shocks.map((v) => (
                  <tr key={v}>
                    <td className="whitespace-nowrap px-2 py-1.5 font-mono text-slate-400">
                      {fmtPct(v)}
                    </td>
                    {result.spot_shocks.map((s) => {
                      const pnlVal = pnlMap.get(`${s}:${v}`) ?? 0;
                      return (
                        <td
                          key={`${s}:${v}`}
                          className={clsx(
                            'px-2 py-1.5 text-center font-mono tabular-nums',
                            pnlColor(pnlVal, maxAbsPnl),
                          )}
                          title={`Spot: ${fmtPct(s)}, Vol: ${fmtPct(v)}, P&L: $${fmtNum(pnlVal)}`}
                        >
                          {fmtNum(pnlVal)}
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

      {/* Empty state */}
      {!result && !error && !loading && (
        <div className="flex flex-col items-center justify-center rounded-lg border border-slate-800 bg-slate-900 py-16">
          <Zap size={48} className="mb-3 text-slate-600" />
          <p className="text-sm text-slate-500">
            Select a book and configure shock ranges, then run the stress test
          </p>
        </div>
      )}
    </div>
  );
}
