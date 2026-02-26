import {
  ArrowLeftRight,
  BarChart3,
  DollarSign,
  TrendingUp,
} from 'lucide-react';

const stats = [
  {
    label: 'Total Trades Today',
    value: '--',
    icon: ArrowLeftRight,
    color: 'text-blue-400',
    bg: 'bg-blue-900/20',
  },
  {
    label: 'Open Positions',
    value: '--',
    icon: BarChart3,
    color: 'text-green-400',
    bg: 'bg-green-900/20',
  },
  {
    label: 'Total P&L',
    value: '--',
    icon: DollarSign,
    color: 'text-emerald-400',
    bg: 'bg-emerald-900/20',
  },
  {
    label: 'VaR (95%)',
    value: '--',
    icon: TrendingUp,
    color: 'text-amber-400',
    bg: 'bg-amber-900/20',
  },
];

export default function DashboardPage() {
  return (
    <div>
      <h1 className="mb-6 text-xl font-bold text-slate-100">Dashboard</h1>

      {/* Stats cards */}
      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        {stats.map((stat) => (
          <div
            key={stat.label}
            className="rounded-lg border border-slate-800 bg-slate-900 p-5"
          >
            <div className="flex items-center justify-between">
              <span className="text-sm text-slate-400">{stat.label}</span>
              <div
                className={`flex h-9 w-9 items-center justify-center rounded-lg ${stat.bg}`}
              >
                <stat.icon size={18} className={stat.color} />
              </div>
            </div>
            <p className="mt-2 text-2xl font-bold text-slate-100">
              {stat.value}
            </p>
          </div>
        ))}
      </div>

      {/* Placeholder content */}
      <div className="mt-8 grid gap-6 lg:grid-cols-2">
        <div className="rounded-lg border border-slate-800 bg-slate-900 p-6">
          <h2 className="mb-4 text-base font-semibold text-slate-200">
            Recent Trades
          </h2>
          <p className="text-sm text-slate-500">
            Connect to the trading API to see recent activity.
          </p>
        </div>

        <div className="rounded-lg border border-slate-800 bg-slate-900 p-6">
          <h2 className="mb-4 text-base font-semibold text-slate-200">
            P&L Summary
          </h2>
          <p className="text-sm text-slate-500">
            Position and P&L data will appear here once connected.
          </p>
        </div>
      </div>
    </div>
  );
}
