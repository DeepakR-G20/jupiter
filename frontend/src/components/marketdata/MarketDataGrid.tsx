import { useCallback, useMemo, useRef, useState } from 'react';
import { AgGridReact } from '@ag-grid-community/react';
import { ClientSideRowModelModule } from '@ag-grid-community/client-side-row-model';
import { ModuleRegistry } from '@ag-grid-community/core';
import type {
  ColDef,
  ValueFormatterParams,
  ICellRendererParams,
} from '@ag-grid-community/core';
import clsx from 'clsx';
import { Wifi, WifiOff } from 'lucide-react';
import { useWebSocket } from '../../hooks/useWebSocket';
import type { MarketQuote } from '../../types';

ModuleRegistry.registerModules([ClientSideRowModelModule]);

function priceFormatter(params: ValueFormatterParams) {
  if (params.value == null) return '';
  return Number(params.value).toLocaleString(undefined, {
    minimumFractionDigits: 2,
    maximumFractionDigits: 6,
  });
}

function volumeFormatter(params: ValueFormatterParams) {
  if (params.value == null) return '';
  const val = Number(params.value);
  if (val >= 1_000_000) return `${(val / 1_000_000).toFixed(2)}M`;
  if (val >= 1_000) return `${(val / 1_000).toFixed(2)}K`;
  return val.toLocaleString(undefined, {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  });
}

function changeCellRenderer(params: ICellRendererParams) {
  if (params.value == null) return null;
  const val = Number(params.value);
  const formatted = val.toFixed(2);
  return (
    <span
      className={clsx(
        'font-medium',
        val > 0 ? 'text-green-400' : val < 0 ? 'text-red-400' : 'text-slate-400',
      )}
    >
      {val > 0 ? '+' : ''}
      {formatted}%
    </span>
  );
}

function bidCellRenderer(params: ICellRendererParams) {
  if (params.value == null) return null;
  const formatted = Number(params.value).toLocaleString(undefined, {
    minimumFractionDigits: 2,
    maximumFractionDigits: 6,
  });
  return <span className="font-medium text-green-400">{formatted}</span>;
}

function askCellRenderer(params: ICellRendererParams) {
  if (params.value == null) return null;
  const formatted = Number(params.value).toLocaleString(undefined, {
    minimumFractionDigits: 2,
    maximumFractionDigits: 6,
  });
  return <span className="font-medium text-red-400">{formatted}</span>;
}

export default function MarketDataGrid() {
  const gridRef = useRef<AgGridReact<MarketQuote>>(null);
  const [quotes, setQuotes] = useState<MarketQuote[]>([]);
  const [wsConnected, setWsConnected] = useState(false);

  // Real-time WebSocket subscription for market data
  useWebSocket(
    'marketdata',
    useCallback((data: unknown) => {
      setWsConnected(true);
      const incoming = data as MarketQuote | MarketQuote[];

      if (Array.isArray(incoming)) {
        // Batch update -- replace entire dataset (initial snapshot)
        setQuotes(incoming);
      } else if (incoming?.instrument_id) {
        // Single quote update
        const gridApi = gridRef.current?.api;
        if (gridApi) {
          // Try transaction for flashing
          const existing = quotes.find(
            (q) => q.instrument_id === incoming.instrument_id,
          );
          if (existing) {
            gridApi.applyTransactionAsync({ update: [incoming] });
          } else {
            gridApi.applyTransactionAsync({ add: [incoming] });
          }
        }

        // Also update state for data consistency
        setQuotes((prev) => {
          const idx = prev.findIndex(
            (q) => q.instrument_id === incoming.instrument_id,
          );
          if (idx >= 0) {
            const updated = [...prev];
            updated[idx] = incoming;
            return updated;
          }
          return [...prev, incoming];
        });
      }
    }, [quotes]),
  );

  const columnDefs = useMemo<ColDef<MarketQuote>[]>(
    () => [
      {
        field: 'symbol',
        headerName: 'Symbol',
        width: 140,
        filter: 'agTextColumnFilter',
        pinned: 'left',
        cellClass: 'font-semibold text-slate-100',
      },
      {
        field: 'bid',
        headerName: 'Bid',
        width: 130,
        type: 'numericColumn',
        cellRenderer: bidCellRenderer,
        filter: 'agNumberColumnFilter',
      },
      {
        field: 'ask',
        headerName: 'Ask',
        width: 130,
        type: 'numericColumn',
        cellRenderer: askCellRenderer,
        filter: 'agNumberColumnFilter',
      },
      {
        field: 'last',
        headerName: 'Last',
        width: 130,
        type: 'numericColumn',
        valueFormatter: priceFormatter,
        filter: 'agNumberColumnFilter',
      },
      {
        field: 'mid',
        headerName: 'Mark',
        width: 130,
        type: 'numericColumn',
        valueFormatter: priceFormatter,
        filter: 'agNumberColumnFilter',
      },
      {
        field: 'volume_24h',
        headerName: 'Volume 24h',
        width: 130,
        type: 'numericColumn',
        valueFormatter: volumeFormatter,
        filter: 'agNumberColumnFilter',
      },
      {
        field: 'change_pct_24h',
        headerName: 'Change 24h',
        width: 130,
        type: 'numericColumn',
        cellRenderer: changeCellRenderer,
        filter: 'agNumberColumnFilter',
      },
      {
        field: 'high_24h',
        headerName: 'High 24h',
        width: 120,
        type: 'numericColumn',
        valueFormatter: priceFormatter,
        filter: 'agNumberColumnFilter',
      },
      {
        field: 'low_24h',
        headerName: 'Low 24h',
        width: 120,
        type: 'numericColumn',
        valueFormatter: priceFormatter,
        filter: 'agNumberColumnFilter',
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
    <div className="flex h-full flex-col">
      <div className="mb-3 flex items-center justify-between">
        <h2 className="text-lg font-semibold text-slate-100">Market Data</h2>
        <div className="flex items-center gap-3">
          <span
            className={clsx(
              'flex items-center gap-1.5 text-xs',
              wsConnected ? 'text-green-400' : 'text-slate-500',
            )}
          >
            {wsConnected ? <Wifi size={12} /> : <WifiOff size={12} />}
            {wsConnected ? 'Live' : 'Waiting for data...'}
          </span>
          <span className="text-sm text-slate-500">
            {quotes.length} instrument{quotes.length !== 1 ? 's' : ''}
          </span>
        </div>
      </div>

      <div className="ag-theme-alpine-dark flex-1" style={{ minHeight: 400 }}>
        {quotes.length === 0 && !wsConnected ? (
          <div className="flex h-full items-center justify-center text-slate-500">
            Waiting for market data feed...
          </div>
        ) : (
          <AgGridReact<MarketQuote>
            ref={gridRef}
            rowData={quotes}
            columnDefs={columnDefs}
            defaultColDef={defaultColDef}
            animateRows={true}
            suppressCellFocus={true}
            getRowId={(params) => params.data.instrument_id}
          />
        )}
      </div>
    </div>
  );
}
