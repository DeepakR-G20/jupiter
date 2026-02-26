import { useQuery } from '@tanstack/react-query';
import { format } from 'date-fns';
import clsx from 'clsx';
import { X, Clock, FileText } from 'lucide-react';
import { getTradeEvents, getTrade } from '../../api/trades';
import type { TradeEvent, Trade } from '../../types';

const EVENT_LABELS: Record<string, { label: string; color: string }> = {
  trade_created: { label: 'Created', color: 'bg-green-900/50 text-green-400' },
  trade_amended: { label: 'Amended', color: 'bg-yellow-900/50 text-yellow-400' },
  trade_cancelled: { label: 'Cancelled', color: 'bg-red-900/50 text-red-400' },
  trade_expired: { label: 'Expired', color: 'bg-slate-700/50 text-slate-400' },
  trade_matured: { label: 'Matured', color: 'bg-blue-900/50 text-blue-400' },
};

function formatTimestamp(ts: string): string {
  try {
    return format(new Date(ts), 'yyyy-MM-dd HH:mm:ss');
  } catch {
    return ts;
  }
}

function renderPayloadDiff(payload: Record<string, unknown>) {
  const entries = Object.entries(payload);
  if (entries.length === 0) {
    return (
      <span className="text-xs text-slate-500 italic">No changes recorded</span>
    );
  }

  return (
    <div className="mt-2 space-y-1">
      {entries.map(([key, value]) => (
        <div key={key} className="flex items-baseline gap-2 text-xs">
          <span className="font-mono text-slate-500">{key}:</span>
          <span className="text-slate-300">
            {typeof value === 'object' ? JSON.stringify(value) : String(value)}
          </span>
        </div>
      ))}
    </div>
  );
}

interface TradeHistoryProps {
  tradeId: string;
  onClose: () => void;
}

export default function TradeHistory({ tradeId, onClose }: TradeHistoryProps) {
  const { data: trade } = useQuery<Trade>({
    queryKey: ['trade', tradeId],
    queryFn: () => getTrade(tradeId),
    enabled: !!tradeId,
  });

  const { data: events = [], isLoading } = useQuery<TradeEvent[]>({
    queryKey: ['tradeEvents', tradeId],
    queryFn: () => getTradeEvents(tradeId),
    enabled: !!tradeId,
  });

  return (
    <div className="flex h-full flex-col rounded-lg border border-slate-800 bg-slate-900">
      {/* Header */}
      <div className="flex items-center justify-between border-b border-slate-800 px-4 py-3">
        <div className="flex items-center gap-2">
          <FileText size={16} className="text-indigo-400" />
          <h3 className="text-sm font-semibold text-slate-100">
            Trade Audit Trail
          </h3>
        </div>
        <button
          onClick={onClose}
          className="rounded p-1 text-slate-400 transition-colors hover:bg-slate-800 hover:text-slate-200"
          title="Close"
        >
          <X size={16} />
        </button>
      </div>

      {/* Trade summary */}
      {trade && (
        <div className="border-b border-slate-800 px-4 py-3">
          <div className="grid grid-cols-2 gap-x-4 gap-y-1 text-xs">
            <div>
              <span className="text-slate-500">Trade ID:</span>{' '}
              <span className="font-mono text-slate-300">{trade.trade_id}</span>
            </div>
            <div>
              <span className="text-slate-500">Instrument:</span>{' '}
              <span className="text-slate-300">{trade.instrument_symbol}</span>
            </div>
            <div>
              <span className="text-slate-500">Direction:</span>{' '}
              <span
                className={clsx(
                  'font-semibold',
                  trade.direction === 'buy'
                    ? 'text-blue-400'
                    : 'text-orange-400',
                )}
              >
                {trade.direction.toUpperCase()}
              </span>
            </div>
            <div>
              <span className="text-slate-500">Qty:</span>{' '}
              <span className="text-slate-300">
                {trade.quantity.toLocaleString()}
              </span>
            </div>
            <div>
              <span className="text-slate-500">Status:</span>{' '}
              <span className="text-slate-300">{trade.trade_status}</span>
            </div>
            <div>
              <span className="text-slate-500">Version:</span>{' '}
              <span className="text-slate-300">{trade.version}</span>
            </div>
          </div>
        </div>
      )}

      {/* Events timeline */}
      <div className="flex-1 overflow-y-auto px-4 py-3">
        {isLoading ? (
          <div className="flex items-center justify-center py-8 text-sm text-slate-500">
            Loading events...
          </div>
        ) : events.length === 0 ? (
          <div className="flex items-center justify-center py-8 text-sm text-slate-500">
            No events recorded
          </div>
        ) : (
          <div className="relative space-y-0">
            {/* Timeline line */}
            <div className="absolute left-[7px] top-3 bottom-3 w-px bg-slate-700" />

            {events.map((event, idx) => {
              const meta = EVENT_LABELS[event.event_type] || {
                label: event.event_type,
                color: 'bg-slate-700/50 text-slate-400',
              };

              return (
                <div key={event.event_id} className="relative pb-4 pl-7">
                  {/* Timeline dot */}
                  <div
                    className={clsx(
                      'absolute left-0 top-1.5 h-[15px] w-[15px] rounded-full border-2 border-slate-900',
                      idx === 0 ? 'bg-indigo-500' : 'bg-slate-600',
                    )}
                  />

                  <div className="rounded-md border border-slate-800 bg-slate-800/50 px-3 py-2.5">
                    <div className="flex items-center justify-between">
                      <span
                        className={clsx(
                          'inline-flex rounded px-1.5 py-0.5 text-xs font-medium',
                          meta.color,
                        )}
                      >
                        {meta.label}
                      </span>
                      <span className="text-xs text-slate-500">
                        v{event.version}
                      </span>
                    </div>

                    <div className="mt-1.5 flex items-center gap-1.5 text-xs text-slate-400">
                      <Clock size={11} />
                      {formatTimestamp(event.created_at)}
                    </div>

                    {/* Payload diff */}
                    {event.payload &&
                      Object.keys(event.payload).length > 0 &&
                      renderPayloadDiff(event.payload)}
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
}
