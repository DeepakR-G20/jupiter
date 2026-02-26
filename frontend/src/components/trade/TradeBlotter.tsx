import { useCallback, useMemo, useRef, useState } from 'react';
import { AgGridReact } from '@ag-grid-community/react';
import { ClientSideRowModelModule } from '@ag-grid-community/client-side-row-model';
import { ModuleRegistry } from '@ag-grid-community/core';
import type { ColDef, ValueFormatterParams } from '@ag-grid-community/core';
import { useQuery } from '@tanstack/react-query';
import { format } from 'date-fns';
import clsx from 'clsx';
import { Wifi, WifiOff } from 'lucide-react';
import { getTrades } from '../../api/trades';
import { useTradeStore } from '../../store/tradeStore';
import { useWebSocket } from '../../hooks/useWebSocket';
import type { Trade } from '../../types';

// Register AG Grid modules
ModuleRegistry.registerModules([ClientSideRowModelModule]);

function statusCellRenderer(params: { value: string }) {
  const color: Record<string, string> = {
    live: 'bg-green-900/50 text-green-400',
    amended: 'bg-yellow-900/50 text-yellow-400',
    cancelled: 'bg-red-900/50 text-red-400',
    expired: 'bg-slate-700/50 text-slate-400',
    matured: 'bg-blue-900/50 text-blue-400',
  };
  return (
    <span
      className={clsx(
        'inline-flex rounded px-1.5 py-0.5 text-xs font-medium',
        color[params.value] || 'text-slate-400',
      )}
    >
      {params.value}
    </span>
  );
}

function directionCellRenderer(params: { value: string }) {
  return (
    <span
      className={clsx(
        'font-semibold',
        params.value === 'buy' ? 'text-blue-400' : 'text-orange-400',
      )}
    >
      {params.value?.toUpperCase()}
    </span>
  );
}

function numberFormatter(params: ValueFormatterParams) {
  if (params.value == null) return '';
  return Number(params.value).toLocaleString(undefined, {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  });
}

function dateFormatter(params: ValueFormatterParams) {
  if (!params.value) return '';
  try {
    return format(new Date(params.value as string), 'yyyy-MM-dd HH:mm');
  } catch {
    return String(params.value);
  }
}

interface TradeBlotterProps {
  onTradeSelect?: (tradeId: string) => void;
}

export default function TradeBlotter({ onTradeSelect }: TradeBlotterProps) {
  const gridRef = useRef<AgGridReact<Trade>>(null);
  const { setTrades, selectTrade } = useTradeStore();
  const [wsConnected, setWsConnected] = useState(false);

  // REST polling as fallback -- reduced to 30s since WebSocket provides real-time
  const { data: trades = [], isLoading } = useQuery({
    queryKey: ['trades'],
    queryFn: () => getTrades(),
    refetchInterval: 30_000,
  });

  // Sync trades to store
  useMemo(() => {
    if (trades.length > 0) {
      setTrades(trades);
    }
  }, [trades, setTrades]);

  // Real-time WebSocket subscription for trade updates
  useWebSocket('trades', useCallback((data: unknown) => {
    setWsConnected(true);
    const gridApi = gridRef.current?.api;
    if (!gridApi) return;

    const event = data as {
      action: 'insert' | 'update' | 'delete';
      trade: Trade;
    };

    if (!event?.trade) return;

    switch (event.action) {
      case 'insert':
        gridApi.applyTransactionAsync({
          add: [event.trade],
          addIndex: 0,
        });
        break;
      case 'update':
        gridApi.applyTransactionAsync({
          update: [event.trade],
        });
        break;
      case 'delete':
        gridApi.applyTransactionAsync({
          remove: [event.trade],
        });
        break;
      default:
        // If no action field, treat as upsert
        gridApi.applyTransactionAsync({
          update: [event.trade],
        });
        break;
    }
  }, []));

  const columnDefs = useMemo<ColDef<Trade>[]>(
    () => [
      {
        field: 'trade_id',
        headerName: 'Trade ID',
        width: 130,
        filter: 'agTextColumnFilter',
      },
      {
        field: 'instrument_symbol',
        headerName: 'Instrument',
        width: 140,
        filter: 'agTextColumnFilter',
      },
      {
        field: 'direction',
        headerName: 'Direction',
        width: 100,
        cellRenderer: directionCellRenderer,
        filter: 'agTextColumnFilter',
      },
      {
        field: 'quantity',
        headerName: 'Qty',
        width: 100,
        type: 'numericColumn',
        valueFormatter: numberFormatter,
        filter: 'agNumberColumnFilter',
      },
      {
        field: 'price',
        headerName: 'Price',
        width: 110,
        type: 'numericColumn',
        valueFormatter: numberFormatter,
        filter: 'agNumberColumnFilter',
      },
      {
        field: 'notional',
        headerName: 'Notional',
        width: 130,
        type: 'numericColumn',
        valueFormatter: numberFormatter,
        filter: 'agNumberColumnFilter',
      },
      {
        field: 'trade_status',
        headerName: 'Status',
        width: 110,
        cellRenderer: statusCellRenderer,
        filter: 'agTextColumnFilter',
      },
      {
        field: 'book_id',
        headerName: 'Book',
        width: 110,
        filter: 'agTextColumnFilter',
      },
      {
        field: 'trader_id',
        headerName: 'Trader',
        width: 110,
        filter: 'agTextColumnFilter',
      },
      {
        field: 'trade_date',
        headerName: 'Date',
        width: 150,
        valueFormatter: dateFormatter,
        filter: 'agDateColumnFilter',
        sort: 'desc',
      },
      {
        field: 'counterparty',
        headerName: 'Counterparty',
        width: 130,
        filter: 'agTextColumnFilter',
      },
      {
        field: 'venue',
        headerName: 'Venue',
        width: 110,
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

  const onRowClicked = useCallback(
    (event: { data: Trade | undefined }) => {
      if (event.data) {
        selectTrade(event.data.trade_id);
        onTradeSelect?.(event.data.trade_id);
      }
    },
    [selectTrade, onTradeSelect],
  );

  return (
    <div className="flex h-full flex-col">
      <div className="mb-3 flex items-center justify-between">
        <h2 className="text-lg font-semibold text-slate-100">Trade Blotter</h2>
        <div className="flex items-center gap-3">
          <span
            className={clsx(
              'flex items-center gap-1.5 text-xs',
              wsConnected ? 'text-green-400' : 'text-slate-500',
            )}
            title={
              wsConnected
                ? 'Receiving real-time updates'
                : 'Polling every 30s (WebSocket not connected)'
            }
          >
            {wsConnected ? <Wifi size={12} /> : <WifiOff size={12} />}
            {wsConnected ? 'Live' : 'Polling'}
          </span>
          <span className="text-sm text-slate-500">
            {trades.length} trade{trades.length !== 1 ? 's' : ''}
          </span>
        </div>
      </div>

      <div className="ag-theme-alpine-dark flex-1" style={{ minHeight: 400 }}>
        {isLoading ? (
          <div className="flex h-full items-center justify-center text-slate-500">
            Loading trades...
          </div>
        ) : (
          <AgGridReact<Trade>
            ref={gridRef}
            rowData={trades}
            columnDefs={columnDefs}
            defaultColDef={defaultColDef}
            animateRows={true}
            rowSelection="single"
            onRowClicked={onRowClicked}
            suppressCellFocus={true}
            getRowId={(params) => params.data.trade_id}
          />
        )}
      </div>
    </div>
  );
}
