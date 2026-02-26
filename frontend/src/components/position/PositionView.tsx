import { useCallback, useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import clsx from 'clsx';
import { Wifi, WifiOff } from 'lucide-react';
import { getPositions } from '../../api/positions';
import { getBooks } from '../../api/books';
import { usePositionStore } from '../../store/positionStore';
import { useWebSocket } from '../../hooks/useWebSocket';
import PositionGrid from './PositionGrid';
import type { Position } from '../../types';

type GroupBy = 'none' | 'book_id' | 'instrument_symbol';

export default function PositionView() {
  const { setPositions, updatePosition } = usePositionStore();
  const [groupBy, setGroupBy] = useState<GroupBy>('none');
  const [selectedBook, setSelectedBook] = useState<string>('');
  const [wsConnected, setWsConnected] = useState(false);

  const { data: books = [] } = useQuery({
    queryKey: ['books'],
    queryFn: getBooks,
  });

  const {
    data: positions = [],
    isLoading,
  } = useQuery({
    queryKey: ['positions', selectedBook],
    queryFn: () => getPositions(selectedBook || undefined),
    refetchInterval: 30_000,
  });

  // Sync to store
  useMemo(() => {
    if (positions.length > 0) {
      setPositions(positions);
    }
  }, [positions, setPositions]);

  // Real-time WebSocket subscription
  useWebSocket(
    'positions',
    useCallback(
      (data: unknown) => {
        setWsConnected(true);
        const event = data as {
          action: 'update' | 'insert' | 'delete';
          position: Position;
        };
        if (event?.position) {
          updatePosition(event.position);
        }
      },
      [updatePosition],
    ),
  );

  // Compute summary
  const summary = useMemo(() => {
    let totalUnrealized = 0;
    let totalRealized = 0;
    let totalMarketValue = 0;
    for (const p of positions) {
      totalUnrealized += p.unrealized_pnl;
      totalRealized += p.realized_pnl;
      totalMarketValue += p.market_value;
    }
    return { totalUnrealized, totalRealized, totalMarketValue };
  }, [positions]);

  const groupByField =
    groupBy === 'none' ? undefined : groupBy;

  return (
    <div className="flex h-full flex-col">
      {/* Header */}
      <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-4">
          <h2 className="text-lg font-semibold text-slate-100">Positions</h2>
          <span
            className={clsx(
              'flex items-center gap-1.5 text-xs',
              wsConnected ? 'text-green-400' : 'text-slate-500',
            )}
          >
            {wsConnected ? <Wifi size={12} /> : <WifiOff size={12} />}
            {wsConnected ? 'Live' : 'Polling'}
          </span>
        </div>

        <div className="flex items-center gap-3">
          {/* Book filter */}
          <select
            value={selectedBook}
            onChange={(e) => setSelectedBook(e.target.value)}
            className="rounded-md border border-slate-700 bg-slate-800 px-2 py-1.5 text-xs text-slate-200 outline-none focus:border-indigo-500"
          >
            <option value="">All Books</option>
            {books.map((b) => (
              <option key={b.book_id} value={b.book_id}>
                {b.book_name}
              </option>
            ))}
          </select>

          {/* Group by toggle */}
          <div className="flex rounded-md border border-slate-700">
            {(
              [
                ['none', 'Flat'],
                ['book_id', 'By Book'],
                ['instrument_symbol', 'By Underlying'],
              ] as [GroupBy, string][]
            ).map(([value, label]) => (
              <button
                key={value}
                onClick={() => setGroupBy(value)}
                className={clsx(
                  'px-2.5 py-1 text-xs font-medium transition-colors',
                  groupBy === value
                    ? 'bg-indigo-600 text-white'
                    : 'bg-slate-800 text-slate-400 hover:text-slate-200',
                  value === 'none' && 'rounded-l-md',
                  value === 'instrument_symbol' && 'rounded-r-md',
                )}
              >
                {label}
              </button>
            ))}
          </div>
        </div>
      </div>

      {/* Summary cards */}
      <div className="mb-4 grid grid-cols-3 gap-4">
        <div className="rounded-lg border border-slate-800 bg-slate-900 px-4 py-3">
          <span className="text-xs text-slate-400">Market Value</span>
          <p className="mt-1 text-lg font-bold text-slate-100">
            {summary.totalMarketValue.toLocaleString(undefined, {
              minimumFractionDigits: 2,
              maximumFractionDigits: 2,
            })}
          </p>
        </div>
        <div className="rounded-lg border border-slate-800 bg-slate-900 px-4 py-3">
          <span className="text-xs text-slate-400">Unrealized P&L</span>
          <p
            className={clsx(
              'mt-1 text-lg font-bold',
              summary.totalUnrealized >= 0 ? 'text-green-400' : 'text-red-400',
            )}
          >
            {summary.totalUnrealized >= 0 ? '+' : ''}
            {summary.totalUnrealized.toLocaleString(undefined, {
              minimumFractionDigits: 2,
              maximumFractionDigits: 2,
            })}
          </p>
        </div>
        <div className="rounded-lg border border-slate-800 bg-slate-900 px-4 py-3">
          <span className="text-xs text-slate-400">Realized P&L</span>
          <p
            className={clsx(
              'mt-1 text-lg font-bold',
              summary.totalRealized >= 0 ? 'text-green-400' : 'text-red-400',
            )}
          >
            {summary.totalRealized >= 0 ? '+' : ''}
            {summary.totalRealized.toLocaleString(undefined, {
              minimumFractionDigits: 2,
              maximumFractionDigits: 2,
            })}
          </p>
        </div>
      </div>

      {/* Grid */}
      <div className="flex-1">
        <PositionGrid
          positions={positions}
          isLoading={isLoading}
          groupByField={groupByField}
        />
      </div>
    </div>
  );
}
