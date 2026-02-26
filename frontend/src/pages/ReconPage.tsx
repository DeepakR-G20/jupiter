import { useState } from 'react';
import { GitCompare, AlertTriangle } from 'lucide-react';
import clsx from 'clsx';
import ReconDashboard from '../components/recon/ReconDashboard';
import BreakGrid from '../components/recon/BreakGrid';

type Tab = 'dashboard' | 'breaks';

const TABS: { id: Tab; label: string; icon: React.ReactNode }[] = [
  { id: 'dashboard', label: 'Dashboard', icon: <GitCompare size={16} /> },
  { id: 'breaks', label: 'Breaks', icon: <AlertTriangle size={16} /> },
];

export default function ReconPage() {
  const [activeTab, setActiveTab] = useState<Tab>('dashboard');

  return (
    <div className="flex h-full flex-col">
      {/* Header + Tabs */}
      <div className="mb-6 flex items-center justify-between">
        <h1 className="text-xl font-bold text-slate-100">Reconciliation</h1>
        <div className="flex rounded-lg border border-slate-800 bg-slate-900 p-0.5">
          {TABS.map((tab) => (
            <button
              key={tab.id}
              type="button"
              onClick={() => setActiveTab(tab.id)}
              className={clsx(
                'flex items-center gap-1.5 rounded-md px-3 py-1.5 text-sm font-medium transition-colors',
                activeTab === tab.id
                  ? 'bg-indigo-600 text-white'
                  : 'text-slate-400 hover:text-slate-200',
              )}
            >
              {tab.icon}
              {tab.label}
            </button>
          ))}
        </div>
      </div>

      {/* Tab Content */}
      <div className="flex-1 overflow-auto">
        {activeTab === 'dashboard' && <ReconDashboard />}
        {activeTab === 'breaks' && <BreakGrid />}
      </div>
    </div>
  );
}
