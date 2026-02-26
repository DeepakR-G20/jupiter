import { NavLink } from 'react-router-dom';
import {
  LayoutDashboard,
  ArrowLeftRight,
  BarChart3,
  ShieldAlert,
  MessageSquare,
  GitCompare,
  Activity,
} from 'lucide-react';
import clsx from 'clsx';

const navItems = [
  { to: '/', label: 'Dashboard', icon: LayoutDashboard },
  { to: '/trades', label: 'Trades', icon: ArrowLeftRight },
  { to: '/positions', label: 'Positions', icon: BarChart3 },
  { to: '/market-data', label: 'Market Data', icon: Activity },
  { to: '/risk', label: 'Risk', icon: ShieldAlert },
  { to: '/chat', label: 'Chat Pricing', icon: MessageSquare },
  { to: '/recon', label: 'Reconciliation', icon: GitCompare },
];

export default function Sidebar() {
  return (
    <aside className="flex h-full w-60 flex-col bg-slate-900 border-r border-slate-800">
      {/* Logo */}
      <div className="flex h-14 items-center gap-2 border-b border-slate-800 px-4">
        <div className="flex h-8 w-8 items-center justify-center rounded-lg bg-indigo-600 text-sm font-bold text-white">
          J
        </div>
        <span className="text-lg font-semibold tracking-tight text-slate-100">
          Jupiter
        </span>
      </div>

      {/* Navigation */}
      <nav className="flex-1 space-y-1 px-3 py-4">
        {navItems.map(({ to, label, icon: Icon }) => (
          <NavLink
            key={to}
            to={to}
            end={to === '/'}
            className={({ isActive }) =>
              clsx(
                'flex items-center gap-3 rounded-lg px-3 py-2 text-sm font-medium transition-colors',
                isActive
                  ? 'bg-indigo-600/20 text-indigo-400'
                  : 'text-slate-400 hover:bg-slate-800 hover:text-slate-200',
              )
            }
          >
            <Icon size={18} />
            {label}
          </NavLink>
        ))}
      </nav>

      {/* Footer */}
      <div className="border-t border-slate-800 px-4 py-3">
        <p className="text-xs text-slate-500">Jupiter Trading v0.1.0</p>
      </div>
    </aside>
  );
}
