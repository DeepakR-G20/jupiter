import { useState } from 'react';
import TradeBlotter from '../components/trade/TradeBlotter';
import TradeTicket from '../components/trade/TradeTicket';
import TradeHistory from '../components/trade/TradeHistory';

export default function TradesPage() {
  const [selectedTradeId, setSelectedTradeId] = useState<string | null>(null);

  return (
    <div className="flex h-full gap-6">
      {/* Blotter -- takes most of the space */}
      <div className="flex-1 overflow-hidden">
        <TradeBlotter onTradeSelect={(id) => setSelectedTradeId(id)} />
      </div>

      {/* Right sidebar: either Trade History or Trade Ticket */}
      <div className="w-96 shrink-0 overflow-y-auto">
        {selectedTradeId ? (
          <TradeHistory
            tradeId={selectedTradeId}
            onClose={() => setSelectedTradeId(null)}
          />
        ) : (
          <TradeTicket />
        )}
      </div>
    </div>
  );
}
