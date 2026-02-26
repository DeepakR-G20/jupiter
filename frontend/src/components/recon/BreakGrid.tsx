import { useCallback, useMemo, useRef, useState } from 'react';
import { AgGridReact } from '@ag-grid-community/react';
import { ClientSideRowModelModule } from '@ag-grid-community/client-side-row-model';
import { ModuleRegistry } from '@ag-grid-community/core';
import type {
  ColDef,
  ICellRendererParams,
  RowClickedEvent,
} from '@ag-grid-community/core';
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import {
  AlertTriangle,
  CheckCircle,
  Clock,
  Filter,
  Search,
  Wrench,
} from 'lucide-react';
import clsx from 'clsx';
import { getBreaks, resolveBreak } from '../../api/recon';
import { useAuthStore } from '../../store/authStore';
import type { Break } from '../../types/recon';
import ResolveBreakModal from './ResolveBreakModal';
import BreakDetail from './BreakDetail';

ModuleRegistry.registerModules([ClientSideRowModelModule]);

// ── Helpers ──

function fmtDate(iso: string): string {
  return new Date(iso).toLocaleString(undefined, {
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  });
}

// ── Cell Renderers ──

function statusCellRenderer(params: ICellRendererParams<Break>) {
  const status = params.value as string;
  const styles: Record<string, string> = {
    open: 'bg-red-500/15 text-red-400 border-red-500/30',
    resolved: 'bg-emerald-500/15 text-emerald-400 border-emerald-500/30',
    acknowledged: 'bg-amber-500/15 text-amber-400 border-amber-500/30',
  };
  const icons: Record<string, React.ReactNode> = {
    open: <AlertTriangle size={10} />,
    resolved: <CheckCircle size={10} />,
    acknowledged: <Clock size={10} />,
  };
  return (
    <span
      className={clsx(
        'inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[11px] font-medium capitalize',
        styles[status] ?? 'bg-slate-500/15 text-slate-400 border-slate-500/30',
      )}
    >
      {icons[status]}
      {status}
    </span>
  );
}

function breakTypeCellRenderer(params: ICellRendererParams<Break>) {
  const breakType = params.value as string;
  const typeStyles: Record<string, string> = {
    quantity_mismatch: 'bg-orange-500/15 text-orange-400 border-orange-500/30',
    price_mismatch: 'bg-purple-500/15 text-purple-400 border-purple-500/30',
    missing_internal: 'bg-red-500/15 text-red-400 border-red-500/30',
    missing_external: 'bg-blue-500/15 text-blue-400 border-blue-500/30',
  };
  return (
    <span
      className={clsx(
        'inline-flex items-center rounded-full border px-2 py-0.5 text-[11px] font-medium',
        typeStyles[breakType] ??
          'bg-slate-500/15 text-slate-400 border-slate-500/30',
      )}
    >
      {breakType.replace(/_/g, ' ')}
    </span>
  );
}

function diffCellRenderer(params: ICellRendererParams<Break>) {
  if (params.value == null) return null;
  const val = Number(params.value);
  const formatted = val.toLocaleString(undefined, {
    minimumFractionDigits: 2,
    maximumFractionDigits: 6,
  });
  return (
    <span
      className={clsx(
        'font-mono text-sm font-semibold tabular-nums',
        val > 0
          ? 'text-emerald-400'
          : val < 0
            ? 'text-red-400'
            : 'text-slate-400',
      )}
    >
      {val > 0 ? '+' : ''}
      {formatted}
    </span>
  );
}

function numberCellRenderer(params: ICellRendererParams<Break>) {
  if (params.value == null) return null;
  return (
    <span className="font-mono tabular-nums text-slate-300">
      {Number(params.value).toLocaleString(undefined, {
        minimumFractionDigits: 2,
        maximumFractionDigits: 6,
      })}
    </span>
  );
}

function dateCellRenderer(params: ICellRendererParams<Break>) {
  if (!params.value) return null;
  return (
    <span className="text-xs text-slate-400">{fmtDate(params.value)}</span>
  );
}

// ── Filter Buttons ──

type StatusFilter = 'all' | 'open' | 'resolved' | 'acknowledged';

const STATUS_FILTERS: { id: StatusFilter; label: string; icon: React.ReactNode }[] = [
  { id: 'all', label: 'All', icon: <Filter size={12} /> },
  { id: 'open', label: 'Open', icon: <AlertTriangle size={12} /> },
  { id: 'resolved', label: 'Resolved', icon: <CheckCircle size={12} /> },
  { id: 'acknowledged', label: 'Acknowledged', icon: <Clock size={12} /> },
];

// ── Main Component ──

interface BreakGridProps {
  exchangeFilter?: string;
}

export default function BreakGrid({ exchangeFilter }: BreakGridProps) {
  const gridRef = useRef<AgGridReact<Break>>(null);
  const queryClient = useQueryClient();
  const user = useAuthStore((s) => s.user);

  const [statusFilter, setStatusFilter] = useState<StatusFilter>('open');
  const [selectedBreak, setSelectedBreak] = useState<Break | null>(null);
  const [resolvingBreak, setResolvingBreak] = useState<Break | null>(null);
  const [quickFilter, setQuickFilter] = useState('');

  // Fetch breaks
  const { data: breaks = [], isLoading } = useQuery({
    queryKey: [
      'recon-breaks',
      statusFilter === 'all' ? undefined : statusFilter,
      exchangeFilter,
    ],
    queryFn: () =>
      getBreaks(
        statusFilter === 'all' ? undefined : statusFilter,
        exchangeFilter,
      ),
    refetchInterval: 30_000,
  });

  // Resolve mutation
  const resolveMutation = useMutation({
    mutationFn: ({
      breakId,
      resolution,
      resolvedBy,
    }: {
      breakId: string;
      resolution: string;
      resolvedBy: string;
    }) => resolveBreak(breakId, resolution, resolvedBy),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['recon-breaks'] });
      queryClient.invalidateQueries({ queryKey: ['recon-status'] });
      setResolvingBreak(null);
    },
  });

  // ── Column Defs ──

  const columnDefs = useMemo<ColDef<Break>[]>(
    () => [
      {
        field: 'exchange',
        headerName: 'Exchange',
        width: 110,
        filter: 'agTextColumnFilter',
        cellClass: 'font-medium text-slate-200',
      },
      {
        field: 'instrument_symbol',
        headerName: 'Instrument',
        width: 150,
        filter: 'agTextColumnFilter',
        cellClass: 'font-semibold text-slate-100',
      },
      {
        field: 'break_type',
        headerName: 'Break Type',
        width: 155,
        filter: 'agTextColumnFilter',
        cellRenderer: breakTypeCellRenderer,
      },
      {
        field: 'internal_quantity',
        headerName: 'Int. Qty',
        width: 120,
        type: 'numericColumn',
        cellRenderer: numberCellRenderer,
        filter: 'agNumberColumnFilter',
      },
      {
        field: 'external_quantity',
        headerName: 'Ext. Qty',
        width: 120,
        type: 'numericColumn',
        cellRenderer: numberCellRenderer,
        filter: 'agNumberColumnFilter',
      },
      {
        field: 'quantity_diff',
        headerName: 'Diff',
        width: 120,
        type: 'numericColumn',
        cellRenderer: diffCellRenderer,
        filter: 'agNumberColumnFilter',
      },
      {
        field: 'status',
        headerName: 'Status',
        width: 130,
        cellRenderer: statusCellRenderer,
        filter: 'agTextColumnFilter',
      },
      {
        field: 'detected_at',
        headerName: 'Detected',
        width: 140,
        cellRenderer: dateCellRenderer,
        filter: 'agDateColumnFilter',
        sort: 'desc',
      },
      {
        headerName: 'Actions',
        width: 100,
        sortable: false,
        filter: false,
        cellRenderer: (params: ICellRendererParams<Break>) => {
          const brk = params.data;
          if (!brk || brk.status === 'resolved') return null;
          return (
            <button
              type="button"
              onClick={(e) => {
                e.stopPropagation();
                setResolvingBreak(brk);
              }}
              className="inline-flex items-center gap-1 rounded px-2 py-1 text-[11px] font-medium text-emerald-400 transition-colors hover:bg-emerald-500/15"
            >
              <Wrench size={11} />
              Resolve
            </button>
          );
        },
      },
    ],
    [],
  );

  const defaultColDef = useMemo<ColDef>(
    () => ({
      sortable: true,
      resizable: true,
    }),
    [],
  );

  const onRowClicked = useCallback(
    (event: RowClickedEvent<Break>) => {
      if (event.data) {
        setSelectedBreak(
          selectedBreak?.break_id === event.data.break_id
            ? null
            : event.data,
        );
      }
    },
    [selectedBreak],
  );

  const onGridReady = useCallback(() => {
    gridRef.current?.api?.sizeColumnsToFit();
  }, []);

  return (
    <div className="flex h-full flex-col gap-4">
      {/* Toolbar */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        {/* Status filters */}
        <div className="flex rounded-lg border border-slate-800 bg-slate-900 p-0.5">
          {STATUS_FILTERS.map((f) => (
            <button
              key={f.id}
              type="button"
              onClick={() => setStatusFilter(f.id)}
              className={clsx(
                'flex items-center gap-1 rounded-md px-3 py-1.5 text-xs font-medium transition-colors',
                statusFilter === f.id
                  ? 'bg-indigo-600 text-white'
                  : 'text-slate-400 hover:text-slate-200',
              )}
            >
              {f.icon}
              {f.label}
            </button>
          ))}
        </div>

        {/* Quick filter */}
        <div className="relative">
          <Search
            size={14}
            className="absolute left-3 top-1/2 -translate-y-1/2 text-slate-500"
          />
          <input
            type="text"
            value={quickFilter}
            onChange={(e) => {
              setQuickFilter(e.target.value);
              gridRef.current?.api?.setGridOption(
                'quickFilterText',
                e.target.value,
              );
            }}
            placeholder="Search breaks..."
            className="rounded-md border border-slate-700 bg-slate-800 py-1.5 pl-8 pr-3 text-sm text-slate-200 placeholder-slate-500 focus:border-indigo-500 focus:outline-none focus:ring-1 focus:ring-indigo-500"
          />
        </div>

        {/* Count */}
        <span className="text-xs text-slate-500">
          {breaks.length} break{breaks.length !== 1 ? 's' : ''}
        </span>
      </div>

      {/* Grid */}
      <div className="flex-1">
        <div
          className="ag-theme-alpine-dark h-full w-full"
          style={{ minHeight: 400 }}
        >
          {isLoading ? (
            <div className="flex h-full items-center justify-center text-slate-500">
              <span className="mr-2 h-4 w-4 animate-spin rounded-full border-2 border-slate-600 border-t-slate-300" />
              Loading breaks...
            </div>
          ) : breaks.length === 0 ? (
            <div className="flex h-full flex-col items-center justify-center text-slate-500">
              <CheckCircle size={32} className="mb-2 text-emerald-600" />
              <p className="text-sm font-medium text-slate-400">
                No breaks found
              </p>
              <p className="text-xs text-slate-600">
                {statusFilter === 'open'
                  ? 'All positions are reconciled'
                  : 'No breaks match the current filter'}
              </p>
            </div>
          ) : (
            <AgGridReact<Break>
              ref={gridRef}
              rowData={breaks}
              columnDefs={columnDefs}
              defaultColDef={defaultColDef}
              animateRows={true}
              suppressCellFocus={true}
              rowSelection="single"
              onRowClicked={onRowClicked}
              getRowId={(params) => params.data.break_id}
              onGridReady={onGridReady}
              rowClass="cursor-pointer"
            />
          )}
        </div>
      </div>

      {/* Detail Panel */}
      {selectedBreak && (
        <div className="mt-2">
          <div className="mb-2 flex items-center justify-between">
            <h3 className="text-sm font-semibold text-slate-300">
              Break Details
            </h3>
            <button
              type="button"
              onClick={() => setSelectedBreak(null)}
              className="text-xs text-slate-500 transition-colors hover:text-slate-300"
            >
              Close
            </button>
          </div>
          <BreakDetail brk={selectedBreak} />
        </div>
      )}

      {/* Resolve Modal */}
      {resolvingBreak && (
        <ResolveBreakModal
          brk={resolvingBreak}
          currentUser={user?.username}
          isSubmitting={resolveMutation.isPending}
          onResolve={(breakId, resolution, resolvedBy) =>
            resolveMutation.mutate({ breakId, resolution, resolvedBy })
          }
          onClose={() => setResolvingBreak(null)}
        />
      )}
    </div>
  );
}
