import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { AgGridReact } from '@ag-grid-community/react';
import { ClientSideRowModelModule } from '@ag-grid-community/client-side-row-model';
import { ModuleRegistry } from '@ag-grid-community/core';
import type { ColDef, ValueFormatterParams } from '@ag-grid-community/core';
import { useQuery } from '@tanstack/react-query';
import {
  TrendingUp,
  TrendingDown,
  Activity,
  Wifi,
  WifiOff,
} from 'lucide-react';
import clsx from 'clsx';
import { getRiskGreeks, getRiskPnL } from '../../api/risk';
import { getBooks } from '../../api/books';
import { useWebSocket } from '../../hooks/useWebSocket';
import type {
  PositionGreeks,
  AggregateGreeks,
  PnLResponse,
} from '../../types';

ModuleRegistry.registerModules([ClientSideRowModelModule]);

// ── Helpers ──

function fmtNum(value: number, decimals = 2): string {
  return value.toLocaleString(undefined, {
    minimumFractionDigits: decimals,
    maximumFractionDigits: decimals,
  });
}

function numberFormatter(params: ValueFormatterParams) {
  if (params.value == null) return '';
  return fmtNum(Number(params.value), 4);
}

function priceFormatter(params: ValueFormatterParams) {
  if (params.value == null) return '';
  return fmtNum(Number(params.value), 2);
}

// ── Cell Renderers ──

function greekCellRenderer(params: { value: number }) {
  if (params.value == null) return null;
  const v = Number(params.value);
  return (
    <span className={v >= 0 ? 'text-emerald-400' : 'text-red-400'}>
      {fmtNum(v, 4)}
    </span>
  );
}

// ── Summary Card ──

interface SummaryCardProps {
  label: string;
  value: number;
  decimals?: number;
  prefix?: string;
  icon: React.ReactNode;
}

function SummaryCard({
  label,
  value,
  decimals = 2,
  prefix = '',
  icon,
}: SummaryCardProps) {
  const isPositive = value >= 0;
  return (
    <div className="rounded-lg border border-slate-800 bg-slate-900 p-4">
      <div className="flex items-center justify-between">
        <span className="text-xs font-medium uppercase tracking-wider text-slate-500">
          {label}
        </span>
        <span className="text-slate-600">{icon}</span>
      </div>
      <div
        className={clsx(
          'mt-2 text-2xl font-bold tabular-nums',
          isPositive ? 'text-emerald-400' : 'text-red-400',
        )}
      >
        {prefix}
        {fmtNum(value, decimals)}
      </div>
    </div>
  );
}

// ── Main Component ──

export default function RiskDashboard() {
  const gridRef = useRef<AgGridReact<PositionGreeks>>(null);
  const [selectedBook, setSelectedBook] = useState<string>('all');
  const [wsConnected, setWsConnected] = useState(false);
  const [aggregate, setAggregate] = useState<AggregateGreeks>({
    total_delta: 0,
    total_gamma: 0,
    total_vega: 0,
    total_theta: 0,
    total_rho: 0,
    total_pnl: 0,
  });
  const [positions, setPositions] = useState<PositionGreeks[]>([]);
  const [pnl, setPnl] = useState<PnLResponse | null>(null);

  // Fetch books for selector
  const { data: books = [] } = useQuery({
    queryKey: ['books'],
    queryFn: getBooks,
  });

  // Fetch Greeks (REST fallback)
  const { data: greeksData } = useQuery({
    queryKey: ['risk-greeks', selectedBook],
    queryFn: () => getRiskGreeks(selectedBook),
    refetchInterval: 30_000,
    enabled: true,
  });

  // Fetch P&L (REST fallback)
  const { data: pnlData } = useQuery({
    queryKey: ['risk-pnl', selectedBook],
    queryFn: () => getRiskPnL(selectedBook),
    refetchInterval: 30_000,
    enabled: true,
  });

  // Sync REST data
  useEffect(() => {
    if (greeksData) {
      setPositions(greeksData.positions);
      setAggregate(greeksData.aggregate);
    }
  }, [greeksData]);

  useEffect(() => {
    if (pnlData) {
      setPnl(pnlData);
    }
  }, [pnlData]);

  // WebSocket: real-time greeks
  useWebSocket(
    'risk.greeks',
    useCallback(
      (data: unknown) => {
        setWsConnected(true);
        const update = data as {
          book_id: string;
          positions: PositionGreeks[];
          aggregate: AggregateGreeks;
        };
        if (!update?.aggregate) return;

        // Only apply if matching selected book or all
        if (selectedBook !== 'all' && update.book_id !== selectedBook) return;

        setAggregate(update.aggregate);
        setPositions(update.positions);

        // Also update grid directly for smooth animation
        const gridApi = gridRef.current?.api;
        if (gridApi) {
          gridApi.setGridOption('rowData', update.positions);
        }
      },
      [selectedBook],
    ),
  );

  // WebSocket: real-time P&L
  useWebSocket(
    'risk.pnl',
    useCallback(
      (data: unknown) => {
        setWsConnected(true);
        const update = data as PnLResponse;
        if (!update) return;
        if (selectedBook !== 'all' && update.book_id !== selectedBook) return;
        setPnl(update);
      },
      [selectedBook],
    ),
  );

  // ── AG Grid Column Defs ──

  const columnDefs = useMemo<ColDef<PositionGreeks>[]>(
    () => [
      {
        field: 'symbol',
        headerName: 'Instrument',
        width: 150,
        filter: 'agTextColumnFilter',
        pinned: 'left',
      },
      {
        field: 'quantity',
        headerName: 'Qty',
        width: 100,
        type: 'numericColumn',
        valueFormatter: priceFormatter,
      },
      {
        field: 'delta',
        headerName: 'Delta',
        width: 110,
        type: 'numericColumn',
        cellRenderer: greekCellRenderer,
      },
      {
        field: 'gamma',
        headerName: 'Gamma',
        width: 110,
        type: 'numericColumn',
        valueFormatter: numberFormatter,
      },
      {
        field: 'vega',
        headerName: 'Vega',
        width: 110,
        type: 'numericColumn',
        valueFormatter: numberFormatter,
      },
      {
        field: 'theta',
        headerName: 'Theta',
        width: 110,
        type: 'numericColumn',
        cellRenderer: greekCellRenderer,
      },
      {
        field: 'rho',
        headerName: 'Rho',
        width: 100,
        type: 'numericColumn',
        valueFormatter: numberFormatter,
      },
      {
        field: 'price',
        headerName: 'Price',
        width: 120,
        type: 'numericColumn',
        valueFormatter: priceFormatter,
      },
      {
        field: 'model_used',
        headerName: 'Model',
        width: 120,
        filter: 'agTextColumnFilter',
      },
    ],
    [],
  );

  const defaultColDef = useMemo<ColDef>(
    () => ({
      sortable: true,
      resizable: true,
      enableCellChangeFlash: true,
    }),
    [],
  );

  return (
    <div className="flex h-full flex-col gap-6">
      {/* Header Row: Book Selector + WS Status */}
      <div className="flex items-center justify-between">
        <div className="flex items-center gap-4">
          <label className="text-sm font-medium text-slate-400">Book</label>
          <select
            value={selectedBook}
            onChange={(e) => setSelectedBook(e.target.value)}
            className="rounded-md border border-slate-700 bg-slate-800 px-3 py-1.5 text-sm text-slate-200 focus:border-indigo-500 focus:outline-none focus:ring-1 focus:ring-indigo-500"
          >
            <option value="all">All Books</option>
            {books.map((b) => (
              <option key={b.book_id} value={b.book_id}>
                {b.book_name}
              </option>
            ))}
          </select>
        </div>
        <span
          className={clsx(
            'flex items-center gap-1.5 text-xs',
            wsConnected ? 'text-emerald-400' : 'text-slate-500',
          )}
        >
          {wsConnected ? <Wifi size={12} /> : <WifiOff size={12} />}
          {wsConnected ? 'Live' : 'Polling'}
        </span>
      </div>

      {/* Summary Cards */}
      <div className="grid grid-cols-2 gap-4 lg:grid-cols-4">
        <SummaryCard
          label="Total P&L"
          value={pnl?.total_pnl ?? aggregate.total_pnl}
          prefix="$"
          icon={
            (pnl?.total_pnl ?? aggregate.total_pnl) >= 0 ? (
              <TrendingUp size={18} />
            ) : (
              <TrendingDown size={18} />
            )
          }
        />
        <SummaryCard
          label="Total Delta"
          value={aggregate.total_delta}
          decimals={4}
          icon={<Activity size={18} />}
        />
        <SummaryCard
          label="Total Gamma"
          value={aggregate.total_gamma}
          decimals={4}
          icon={<Activity size={18} />}
        />
        <SummaryCard
          label="Total Vega"
          value={aggregate.total_vega}
          decimals={4}
          icon={<Activity size={18} />}
        />
      </div>

      {/* P&L Breakdown */}
      {pnl && (
        <div className="grid grid-cols-2 gap-4 lg:grid-cols-4">
          <div className="rounded-lg border border-slate-800 bg-slate-900 px-4 py-3">
            <p className="text-xs font-medium uppercase tracking-wider text-slate-500">
              Daily P&L
            </p>
            <p
              className={clsx(
                'mt-1 text-lg font-semibold tabular-nums',
                pnl.daily_pnl >= 0 ? 'text-emerald-400' : 'text-red-400',
              )}
            >
              ${fmtNum(pnl.daily_pnl)}
            </p>
          </div>
          <div className="rounded-lg border border-slate-800 bg-slate-900 px-4 py-3">
            <p className="text-xs font-medium uppercase tracking-wider text-slate-500">
              Realized P&L
            </p>
            <p
              className={clsx(
                'mt-1 text-lg font-semibold tabular-nums',
                pnl.realized_pnl >= 0 ? 'text-emerald-400' : 'text-red-400',
              )}
            >
              ${fmtNum(pnl.realized_pnl)}
            </p>
          </div>
          <div className="rounded-lg border border-slate-800 bg-slate-900 px-4 py-3">
            <p className="text-xs font-medium uppercase tracking-wider text-slate-500">
              Unrealized P&L
            </p>
            <p
              className={clsx(
                'mt-1 text-lg font-semibold tabular-nums',
                pnl.unrealized_pnl >= 0
                  ? 'text-emerald-400'
                  : 'text-red-400',
              )}
            >
              ${fmtNum(pnl.unrealized_pnl)}
            </p>
          </div>
          <div className="rounded-lg border border-slate-800 bg-slate-900 px-4 py-3">
            <p className="text-xs font-medium uppercase tracking-wider text-slate-500">
              Total Theta
            </p>
            <p
              className={clsx(
                'mt-1 text-lg font-semibold tabular-nums',
                aggregate.total_theta >= 0
                  ? 'text-emerald-400'
                  : 'text-red-400',
              )}
            >
              {fmtNum(aggregate.total_theta, 4)}
            </p>
          </div>
        </div>
      )}

      {/* Greeks Grid */}
      <div className="flex-1">
        <div className="mb-3 flex items-center justify-between">
          <h2 className="text-sm font-semibold text-slate-300">
            Position Greeks
          </h2>
          <span className="text-xs text-slate-500">
            {positions.length} position{positions.length !== 1 ? 's' : ''}
          </span>
        </div>
        <div className="ag-theme-alpine-dark" style={{ height: 400 }}>
          <AgGridReact<PositionGreeks>
            ref={gridRef}
            rowData={positions}
            columnDefs={columnDefs}
            defaultColDef={defaultColDef}
            animateRows={true}
            suppressCellFocus={true}
            getRowId={(params) => params.data.instrument_id}
          />
        </div>
      </div>
    </div>
  );
}
