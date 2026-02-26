import { useState } from 'react';
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import {
  AlertTriangle,
  CheckCircle,
  Clock,
  GitCompare,
  RefreshCw,
  Shield,
  Activity,
  Loader2,
} from 'lucide-react';
import clsx from 'clsx';
import { getReconStatus, runRecon } from '../../api/recon';
import type { ExchangeReconStatus } from '../../types/recon';

// ── Helpers ──

function fmtDate(iso: string | null | undefined): string {
  if (!iso) return 'Never';
  return new Date(iso).toLocaleString(undefined, {
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  });
}

function timeAgo(iso: string | null | undefined): string {
  if (!iso) return 'Never';
  const diff = Date.now() - new Date(iso).getTime();
  const minutes = Math.floor(diff / 60_000);
  if (minutes < 1) return 'Just now';
  if (minutes < 60) return `${minutes}m ago`;
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return `${hours}h ago`;
  const days = Math.floor(hours / 24);
  return `${days}d ago`;
}

// ── Summary Card ──

interface SummaryCardProps {
  label: string;
  value: string | number;
  icon: React.ReactNode;
  variant?: 'default' | 'danger' | 'success' | 'info';
}

function SummaryCard({
  label,
  value,
  icon,
  variant = 'default',
}: SummaryCardProps) {
  const valueColor: Record<string, string> = {
    default: 'text-slate-100',
    danger: 'text-red-400',
    success: 'text-emerald-400',
    info: 'text-blue-400',
  };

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
          valueColor[variant],
        )}
      >
        {value}
      </div>
    </div>
  );
}

// ── Exchange Status Row ──

function ExchangeStatusIndicator({ status }: { status: string }) {
  const config: Record<string, { color: string; bg: string; label: string }> = {
    ok: {
      color: 'text-emerald-400',
      bg: 'bg-emerald-400',
      label: 'OK',
    },
    warning: {
      color: 'text-amber-400',
      bg: 'bg-amber-400',
      label: 'Warning',
    },
    error: {
      color: 'text-red-400',
      bg: 'bg-red-400',
      label: 'Error',
    },
    pending: {
      color: 'text-slate-400',
      bg: 'bg-slate-400',
      label: 'Pending',
    },
  };

  const c = config[status] ?? config.pending;

  return (
    <span className={clsx('flex items-center gap-1.5 text-xs font-medium', c.color)}>
      <span className={clsx('h-2 w-2 rounded-full', c.bg)} />
      {c.label}
    </span>
  );
}

interface ExchangeRowProps {
  exchange: ExchangeReconStatus;
  isRunning: boolean;
  onRun: (exchange: string) => void;
}

function ExchangeRow({ exchange, isRunning, onRun }: ExchangeRowProps) {
  return (
    <tr className="border-b border-slate-800/50 transition-colors hover:bg-slate-800/30">
      <td className="py-3 pl-4 pr-3">
        <div className="flex items-center gap-2">
          <Shield size={14} className="text-indigo-400" />
          <span className="text-sm font-semibold capitalize text-slate-200">
            {exchange.exchange}
          </span>
        </div>
      </td>
      <td className="px-3 py-3">
        <ExchangeStatusIndicator status={exchange.status} />
      </td>
      <td className="px-3 py-3">
        <span className="text-sm tabular-nums text-slate-300">
          {exchange.positions_matched.toLocaleString()}
        </span>
      </td>
      <td className="px-3 py-3">
        <span
          className={clsx(
            'text-sm font-semibold tabular-nums',
            exchange.open_breaks > 0 ? 'text-red-400' : 'text-emerald-400',
          )}
        >
          {exchange.open_breaks}
        </span>
      </td>
      <td className="px-3 py-3">
        <div className="flex flex-col">
          <span className="text-xs text-slate-400">
            {fmtDate(exchange.last_recon)}
          </span>
          <span className="text-[10px] text-slate-600">
            {timeAgo(exchange.last_recon)}
          </span>
        </div>
      </td>
      <td className="py-3 pl-3 pr-4">
        <button
          type="button"
          onClick={() => onRun(exchange.exchange)}
          disabled={isRunning}
          className={clsx(
            'inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 text-xs font-medium transition-colors',
            isRunning
              ? 'cursor-not-allowed bg-slate-800 text-slate-500'
              : 'bg-indigo-600/20 text-indigo-400 hover:bg-indigo-600/30',
          )}
        >
          {isRunning ? (
            <>
              <Loader2 size={12} className="animate-spin" />
              Running...
            </>
          ) : (
            <>
              <RefreshCw size={12} />
              Run Recon
            </>
          )}
        </button>
      </td>
    </tr>
  );
}

// ── Main Component ──

export default function ReconDashboard() {
  const queryClient = useQueryClient();
  const [runningExchanges, setRunningExchanges] = useState<Set<string>>(
    new Set(),
  );

  // Fetch recon status (auto-refresh every 30s)
  const {
    data: reconStatus,
    isLoading,
    isError,
  } = useQuery({
    queryKey: ['recon-status'],
    queryFn: getReconStatus,
    refetchInterval: 30_000,
  });

  // Run recon mutation
  const runReconMutation = useMutation({
    mutationFn: runRecon,
    onMutate: (exchange) => {
      setRunningExchanges((prev) => new Set(prev).add(exchange));
    },
    onSettled: (_data, _error, exchange) => {
      setRunningExchanges((prev) => {
        const next = new Set(prev);
        next.delete(exchange);
        return next;
      });
      queryClient.invalidateQueries({ queryKey: ['recon-status'] });
      queryClient.invalidateQueries({ queryKey: ['recon-breaks'] });
    },
  });

  // Derived values
  const totalPositionsMatched =
    reconStatus?.exchanges.reduce(
      (acc, e) => acc + e.positions_matched,
      0,
    ) ?? 0;

  if (isLoading) {
    return (
      <div className="flex h-64 items-center justify-center">
        <Loader2 size={24} className="animate-spin text-slate-500" />
        <span className="ml-2 text-sm text-slate-500">
          Loading reconciliation status...
        </span>
      </div>
    );
  }

  if (isError || !reconStatus) {
    return (
      <div className="flex h-64 flex-col items-center justify-center rounded-lg border border-slate-800 bg-slate-900">
        <AlertTriangle size={32} className="mb-2 text-amber-500" />
        <p className="text-sm font-medium text-slate-300">
          Unable to load reconciliation status
        </p>
        <p className="mt-1 text-xs text-slate-500">
          The reconciliation service may be unavailable. Check your connection
          and try again.
        </p>
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-6">
      {/* Summary Cards */}
      <div className="grid grid-cols-2 gap-4 lg:grid-cols-4">
        <SummaryCard
          label="Open Breaks"
          value={reconStatus.open_breaks}
          icon={<AlertTriangle size={18} />}
          variant={reconStatus.open_breaks > 0 ? 'danger' : 'success'}
        />
        <SummaryCard
          label="Resolved Today"
          value={reconStatus.resolved_today}
          icon={<CheckCircle size={18} />}
          variant="success"
        />
        <SummaryCard
          label="Last Run"
          value={timeAgo(reconStatus.last_run)}
          icon={<Clock size={18} />}
          variant="info"
        />
        <SummaryCard
          label="Positions Matched"
          value={totalPositionsMatched.toLocaleString()}
          icon={<Activity size={18} />}
          variant="default"
        />
      </div>

      {/* Exchange Status Table */}
      <div className="rounded-lg border border-slate-800 bg-slate-900">
        <div className="flex items-center justify-between border-b border-slate-800 px-4 py-3">
          <div className="flex items-center gap-2">
            <GitCompare size={16} className="text-indigo-400" />
            <h2 className="text-sm font-semibold text-slate-200">
              Exchange Reconciliation Status
            </h2>
          </div>
          <span className="text-xs text-slate-500">
            {reconStatus.exchanges.length} exchange
            {reconStatus.exchanges.length !== 1 ? 's' : ''}
          </span>
        </div>

        {reconStatus.exchanges.length === 0 ? (
          <div className="flex flex-col items-center justify-center py-12">
            <Shield size={32} className="mb-2 text-slate-700" />
            <p className="text-sm text-slate-500">
              No exchanges configured for reconciliation
            </p>
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full">
              <thead>
                <tr className="border-b border-slate-800 text-left">
                  <th className="py-2.5 pl-4 pr-3 text-xs font-medium uppercase tracking-wider text-slate-500">
                    Exchange
                  </th>
                  <th className="px-3 py-2.5 text-xs font-medium uppercase tracking-wider text-slate-500">
                    Status
                  </th>
                  <th className="px-3 py-2.5 text-xs font-medium uppercase tracking-wider text-slate-500">
                    Matched
                  </th>
                  <th className="px-3 py-2.5 text-xs font-medium uppercase tracking-wider text-slate-500">
                    Open Breaks
                  </th>
                  <th className="px-3 py-2.5 text-xs font-medium uppercase tracking-wider text-slate-500">
                    Last Recon
                  </th>
                  <th className="py-2.5 pl-3 pr-4 text-xs font-medium uppercase tracking-wider text-slate-500">
                    Action
                  </th>
                </tr>
              </thead>
              <tbody>
                {reconStatus.exchanges.map((exchange) => (
                  <ExchangeRow
                    key={exchange.exchange}
                    exchange={exchange}
                    isRunning={runningExchanges.has(exchange.exchange)}
                    onRun={(ex) => runReconMutation.mutate(ex)}
                  />
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>

      {/* Recent Run Result Toast (shown after mutation success) */}
      {runReconMutation.isSuccess && runReconMutation.data && (
        <div className="rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-4 py-3">
          <div className="flex items-center gap-2">
            <CheckCircle size={16} className="text-emerald-400" />
            <span className="text-sm font-medium text-emerald-300">
              Reconciliation completed
            </span>
          </div>
          <div className="mt-1 flex items-center gap-4 text-xs text-emerald-400/70">
            <span>
              Positions matched:{' '}
              <span className="font-semibold text-emerald-400">
                {runReconMutation.data.positions_matched}
              </span>
            </span>
            <span>
              Breaks found:{' '}
              <span
                className={clsx(
                  'font-semibold',
                  runReconMutation.data.breaks_found > 0
                    ? 'text-red-400'
                    : 'text-emerald-400',
                )}
              >
                {runReconMutation.data.breaks_found}
              </span>
            </span>
            <span className="font-mono text-[10px] text-emerald-400/50">
              Run: {runReconMutation.data.run_id}
            </span>
          </div>
        </div>
      )}

      {/* Error toast */}
      {runReconMutation.isError && (
        <div className="rounded-lg border border-red-500/30 bg-red-500/10 px-4 py-3">
          <div className="flex items-center gap-2">
            <AlertTriangle size={16} className="text-red-400" />
            <span className="text-sm font-medium text-red-300">
              Reconciliation failed
            </span>
          </div>
          <p className="mt-1 text-xs text-red-400/70">
            {(runReconMutation.error as Error)?.message ??
              'An unexpected error occurred. Please try again.'}
          </p>
        </div>
      )}
    </div>
  );
}
