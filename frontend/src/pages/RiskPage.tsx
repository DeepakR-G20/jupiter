import { useState } from 'react';
import { ShieldAlert, Calculator, Zap, BarChart3 } from 'lucide-react';
import clsx from 'clsx';
import RiskDashboard from '../components/risk/RiskDashboard';
import PricingCalculator from '../components/risk/PricingCalculator';
import StressTestView from '../components/risk/StressTestView';
import RiskSlide from '../components/risk/RiskSlide';

type Tab = 'dashboard' | 'pricing' | 'stress' | 'slide';

const TABS: { id: Tab; label: string; icon: React.ReactNode }[] = [
  { id: 'pricing', label: 'Price & Book', icon: <Calculator size={16} /> },
  { id: 'dashboard', label: 'Risk Dashboard', icon: <ShieldAlert size={16} /> },
  { id: 'stress', label: 'Stress Test', icon: <Zap size={16} /> },
  { id: 'slide', label: 'Risk Slide', icon: <BarChart3 size={16} /> },
];

export default function RiskPage() {
  const [activeTab, setActiveTab] = useState<Tab>('pricing');

  return (
    <div className="flex h-full flex-col">
      {/* Header + Tabs */}
      <div className="mb-6 flex items-center justify-between">
        <h1 className="text-xl font-bold text-slate-100">Risk</h1>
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
        {activeTab === 'dashboard' && <RiskDashboard />}
        {activeTab === 'pricing' && <PricingCalculator />}
        {activeTab === 'stress' && <StressTestView />}
        {activeTab === 'slide' && <RiskSlide />}
      </div>
    </div>
  );
}
