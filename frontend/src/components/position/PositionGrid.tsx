import { useCallback, useMemo, useRef } from 'react';
import { AgGridReact } from '@ag-grid-community/react';
import { ClientSideRowModelModule } from '@ag-grid-community/client-side-row-model';
import { ModuleRegistry } from '@ag-grid-community/core';
import type {
  ColDef,
  ValueFormatterParams,
  ICellRendererParams,
} from '@ag-grid-community/core';
import clsx from 'clsx';
import type { Position } from '../../types';

ModuleRegistry.registerModules([ClientSideRowModelModule]);

function numberFormatter(params: ValueFormatterParams) {
  if (params.value == null) return '';
  return Number(params.value).toLocaleString(undefined, {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  });
}

function pnlCellRenderer(params: ICellRendererParams) {
  if (params.value == null) return null;
  const val = Number(params.value);
  const formatted = val.toLocaleString(undefined, {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  });
  return (
    <span
      className={clsx(
        'font-medium',
        val > 0 ? 'text-green-400' : val < 0 ? 'text-red-400' : 'text-slate-400',
      )}
    >
      {val > 0 ? '+' : ''}
      {formatted}
    </span>
  );
}

function quantityCellRenderer(params: ICellRendererParams) {
  if (params.value == null) return null;
  const val = Number(params.value);
  const formatted = val.toLocaleString(undefined, {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  });
  return (
    <span
      className={clsx(
        'font-medium',
        val > 0 ? 'text-blue-400' : val < 0 ? 'text-orange-400' : 'text-slate-400',
      )}
    >
      {formatted}
    </span>
  );
}

interface PositionGridProps {
  positions: Position[];
  isLoading: boolean;
  groupByField?: 'book_id' | 'instrument_symbol';
}

export default function PositionGrid({
  positions,
  isLoading,
  groupByField,
}: PositionGridProps) {
  const gridRef = useRef<AgGridReact<Position>>(null);

  const columnDefs = useMemo<ColDef<Position>[]>(
    () => [
      {
        field: 'instrument_symbol',
        headerName: 'Instrument',
        width: 150,
        filter: 'agTextColumnFilter',
        rowGroup: groupByField === 'instrument_symbol',
        hide: groupByField === 'instrument_symbol',
      },
      {
        field: 'book_id',
        headerName: 'Book',
        width: 120,
        filter: 'agTextColumnFilter',
        rowGroup: groupByField === 'book_id',
        hide: groupByField === 'book_id',
      },
      {
        field: 'net_quantity',
        headerName: 'Net Qty',
        width: 120,
        type: 'numericColumn',
        cellRenderer: quantityCellRenderer,
        filter: 'agNumberColumnFilter',
      },
      {
        field: 'average_price',
        headerName: 'Avg Entry Price',
        width: 140,
        type: 'numericColumn',
        valueFormatter: numberFormatter,
        filter: 'agNumberColumnFilter',
      },
      {
        field: 'cost_basis',
        headerName: 'Cost Basis',
        width: 130,
        type: 'numericColumn',
        valueFormatter: numberFormatter,
        filter: 'agNumberColumnFilter',
      },
      {
        field: 'market_value',
        headerName: 'Market Value',
        width: 140,
        type: 'numericColumn',
        valueFormatter: numberFormatter,
        filter: 'agNumberColumnFilter',
      },
      {
        field: 'unrealized_pnl',
        headerName: 'Unrealized P&L',
        width: 150,
        type: 'numericColumn',
        cellRenderer: pnlCellRenderer,
        filter: 'agNumberColumnFilter',
      },
      {
        field: 'realized_pnl',
        headerName: 'Realized P&L',
        width: 140,
        type: 'numericColumn',
        cellRenderer: pnlCellRenderer,
        filter: 'agNumberColumnFilter',
      },
      {
        field: 'total_pnl',
        headerName: 'Total P&L',
        width: 140,
        type: 'numericColumn',
        cellRenderer: pnlCellRenderer,
        filter: 'agNumberColumnFilter',
      },
    ],
    [groupByField],
  );

  const defaultColDef = useMemo<ColDef>(
    () => ({
      sortable: true,
      resizable: true,
      enableCellChangeFlash: true,
    }),
    [],
  );

  const onGridReady = useCallback(() => {
    gridRef.current?.api?.sizeColumnsToFit();
  }, []);

  return (
    <div className="ag-theme-alpine-dark h-full w-full" style={{ minHeight: 400 }}>
      {isLoading ? (
        <div className="flex h-full items-center justify-center text-slate-500">
          Loading positions...
        </div>
      ) : positions.length === 0 ? (
        <div className="flex h-full items-center justify-center text-slate-500">
          No positions to display
        </div>
      ) : (
        <AgGridReact<Position>
          ref={gridRef}
          rowData={positions}
          columnDefs={columnDefs}
          defaultColDef={defaultColDef}
          animateRows={true}
          suppressCellFocus={true}
          getRowId={(params) => params.data.position_id}
          onGridReady={onGridReady}
        />
      )}
    </div>
  );
}
