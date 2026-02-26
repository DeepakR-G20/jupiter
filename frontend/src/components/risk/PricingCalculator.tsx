import { useCallback, useState } from 'react';
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { useNavigate } from 'react-router-dom';
import { Calculator, Loader2, CheckCircle, ArrowRight } from 'lucide-react';
import clsx from 'clsx';
import { priceInstrument, listModels } from '../../api/risk';
import { getBooks } from '../../api/books';
import { getInstruments } from '../../api/instruments';
import { createTrade } from '../../api/trades';
import type { PriceRequest, PriceResponse, ModelInfo, Book, Instrument } from '../../types';

// ── Helpers ──

function fmtNum(value: number | undefined, decimals = 4): string {
  if (value == null) return '--';
  return value.toLocaleString(undefined, {
    minimumFractionDigits: decimals,
    maximumFractionDigits: decimals,
  });
}

const SPOT_DEFAULTS: Record<string, number> = {
  BTC: 68000, ETH: 3500, SOL: 145, AVAX: 38, DOGE: 0.16,
  AAPL: 175, MSFT: 420, GOOGL: 155, AMZN: 185, NVDA: 880, META: 500, TSLA: 175,
  SPY: 520, QQQ: 445, ES: 5250, NQ: 18500,
  GC: 2350, SI: 28, CL: 78,
  EURUSD: 1.085, GBPUSD: 1.27, USDJPY: 150,
};

const UNDERLYINGS = Object.keys(SPOT_DEFAULTS);

const TENORS = [
  { label: '1 Week', years: 1 / 52 },
  { label: '2 Weeks', years: 2 / 52 },
  { label: '1 Month', years: 1 / 12 },
  { label: '3 Months', years: 0.25 },
  { label: '6 Months', years: 0.5 },
  { label: '9 Months', years: 0.75 },
  { label: '1 Year', years: 1.0 },
];

// ── Main Component ──

export default function PricingCalculator() {
  const navigate = useNavigate();
  const queryClient = useQueryClient();

  // Pricing form state
  const [underlying, setUnderlying] = useState('BTC');
  const [optionType, setOptionType] = useState<'call' | 'put'>('call');
  const [strike, setStrike] = useState(70000);
  const [tenorYears, setTenorYears] = useState(0.25);
  const [volatility, setVolatility] = useState(0.80);
  const [riskFreeRate, setRiskFreeRate] = useState(0.05);
  const [modelName, setModelName] = useState('');

  // Booking form state
  const [direction, setDirection] = useState<'buy' | 'sell'>('buy');
  const [quantity, setQuantity] = useState(1);
  const [bookId, setBookId] = useState('');

  // Results
  const [result, setResult] = useState<PriceResponse | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [bookingSuccess, setBookingSuccess] = useState<string | null>(null);

  const spot = SPOT_DEFAULTS[underlying] ?? 100;

  // Fetch models, books, instruments
  const { data: models = [] } = useQuery<ModelInfo[]>({
    queryKey: ['risk-models'],
    queryFn: listModels,
  });

  const { data: books = [] } = useQuery<Book[]>({
    queryKey: ['books'],
    queryFn: getBooks,
  });

  const { data: instruments = [] } = useQuery<Instrument[]>({
    queryKey: ['instruments'],
    queryFn: () => getInstruments({}),
  });

  // Set default book when books load
  if (books.length > 0 && !bookId) {
    setBookId(books[0].book_id);
  }

  // Price handler
  const handlePrice = useCallback(async () => {
    setLoading(true);
    setError(null);
    setResult(null);
    setBookingSuccess(null);
    try {
      const payload: PriceRequest = {
        instrument_type: 'option',
        option_type: optionType,
        spot,
        strike,
        time_to_expiry: tenorYears,
        risk_free_rate: riskFreeRate,
        volatility,
        notional: quantity,
      };
      if (modelName) {
        payload.model_name = modelName;
      }
      const res = await priceInstrument(payload);
      setResult(res);
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : 'Pricing request failed');
    } finally {
      setLoading(false);
    }
  }, [underlying, optionType, spot, strike, tenorYears, riskFreeRate, volatility, quantity, modelName]);

  // Book trade mutation
  const bookTrade = useMutation({
    mutationFn: createTrade,
    onSuccess: (trade) => {
      setBookingSuccess(trade.trade_id);
      queryClient.invalidateQueries({ queryKey: ['trades'] });
      queryClient.invalidateQueries({ queryKey: ['risk-greeks'] });
    },
    onError: (err: Error) => {
      setError(`Booking failed: ${err.message}`);
    },
  });

  // Find matching instrument for booking
  const findInstrument = useCallback((): Instrument | undefined => {
    const suffix = optionType === 'call' ? 'C' : 'P';
    // Try to find an exact match by underlying + option type + strike
    return instruments.find((i) => {
      if (i.instrument_type !== 'option') return false;
      if (i.underlying !== underlying) return false;
      if (i.option_type !== optionType) return false;
      if (i.strike != null && Math.abs(i.strike - strike) < 0.01) return true;
      return false;
    });
  }, [instruments, underlying, optionType, strike]);

  const handleBook = useCallback(() => {
    if (!result || !bookId) return;

    const matchedInstrument = findInstrument();
    if (!matchedInstrument) {
      // Fall back to any option instrument for the underlying
      const fallback = instruments.find(
        (i) => i.underlying === underlying && i.instrument_type === 'option',
      );
      if (!fallback) {
        setError(`No matching instrument found for ${underlying} ${strike} ${optionType}. Try a different strike.`);
        return;
      }
      bookTrade.mutate({
        book_id: bookId,
        instrument_id: fallback.instrument_id,
        direction,
        quantity,
        price: result.price,
        counterparty: '',
        venue: 'OTC',
        strategy_tag: `${underlying}-${optionType}-${strike}`,
        notes: `Priced via calculator: ${underlying} ${strike} ${optionType}, spot=${spot}, vol=${volatility}, model=${result.model_used}`,
      });
      return;
    }

    bookTrade.mutate({
      book_id: bookId,
      instrument_id: matchedInstrument.instrument_id,
      direction,
      quantity,
      price: result.price,
      counterparty: '',
      venue: 'OTC',
      strategy_tag: `${underlying}-${optionType}-${strike}`,
      notes: `Priced via calculator: ${underlying} ${strike} ${optionType}, spot=${spot}, vol=${volatility}, model=${result.model_used}`,
    });
  }, [result, bookId, findInstrument, instruments, underlying, strike, optionType, direction, quantity, spot, volatility, bookTrade]);

  return (
    <div className="flex gap-6">
      {/* ─── Form Panel ─── */}
      <div className="w-[420px] shrink-0 space-y-5 rounded-lg border border-slate-800 bg-slate-900 p-6">
        <div className="flex items-center gap-2">
          <Calculator size={18} className="text-indigo-400" />
          <h2 className="text-sm font-semibold text-slate-200">
            Price & Book
          </h2>
        </div>

        {/* Underlying */}
        <div>
          <label className="mb-1 block text-xs font-medium text-slate-400">
            Underlying
          </label>
          <select
            value={underlying}
            onChange={(e) => {
              setUnderlying(e.target.value);
              // Reset strike to ATM
              const newSpot = SPOT_DEFAULTS[e.target.value] ?? 100;
              setStrike(Math.round(newSpot));
              setResult(null);
            }}
            className="w-full rounded-md border border-slate-700 bg-slate-800 px-3 py-2 text-sm text-slate-200 focus:border-indigo-500 focus:outline-none focus:ring-1 focus:ring-indigo-500"
          >
            {UNDERLYINGS.map((u) => (
              <option key={u} value={u}>
                {u} (${SPOT_DEFAULTS[u]?.toLocaleString()})
              </option>
            ))}
          </select>
        </div>

        {/* Option Type Toggle */}
        <div>
          <label className="mb-1 block text-xs font-medium text-slate-400">
            Option Type
          </label>
          <div className="flex rounded-md border border-slate-700">
            <button
              type="button"
              onClick={() => { setOptionType('call'); setResult(null); }}
              className={clsx(
                'flex-1 rounded-l-md px-4 py-2 text-sm font-medium transition-colors',
                optionType === 'call'
                  ? 'bg-emerald-600 text-white'
                  : 'bg-slate-800 text-slate-400 hover:bg-slate-700',
              )}
            >
              Call
            </button>
            <button
              type="button"
              onClick={() => { setOptionType('put'); setResult(null); }}
              className={clsx(
                'flex-1 rounded-r-md px-4 py-2 text-sm font-medium transition-colors',
                optionType === 'put'
                  ? 'bg-red-600 text-white'
                  : 'bg-slate-800 text-slate-400 hover:bg-slate-700',
              )}
            >
              Put
            </button>
          </div>
        </div>

        {/* Strike + Tenor row */}
        <div className="grid grid-cols-2 gap-3">
          <NumericField
            label="Strike"
            value={strike}
            onChange={(v) => { setStrike(v); setResult(null); }}
          />
          <div>
            <label className="mb-1 block text-xs font-medium text-slate-400">
              Expiry
            </label>
            <select
              value={tenorYears}
              onChange={(e) => { setTenorYears(parseFloat(e.target.value)); setResult(null); }}
              className="w-full rounded-md border border-slate-700 bg-slate-800 px-3 py-2 text-sm text-slate-200 focus:border-indigo-500 focus:outline-none focus:ring-1 focus:ring-indigo-500"
            >
              {TENORS.map((t) => (
                <option key={t.label} value={t.years}>
                  {t.label}
                </option>
              ))}
            </select>
          </div>
        </div>

        {/* Vol + Rate row */}
        <div className="grid grid-cols-2 gap-3">
          <NumericField
            label="Volatility"
            value={volatility}
            onChange={(v) => { setVolatility(v); setResult(null); }}
            step={0.01}
          />
          <NumericField
            label="Risk Free Rate"
            value={riskFreeRate}
            onChange={(v) => { setRiskFreeRate(v); setResult(null); }}
            step={0.001}
          />
        </div>

        {/* Model */}
        <div>
          <label className="mb-1 block text-xs font-medium text-slate-400">
            Model
          </label>
          <select
            value={modelName}
            onChange={(e) => setModelName(e.target.value)}
            className="w-full rounded-md border border-slate-700 bg-slate-800 px-3 py-2 text-sm text-slate-200 focus:border-indigo-500 focus:outline-none focus:ring-1 focus:ring-indigo-500"
          >
            <option value="">Black-Scholes (default)</option>
            {models.map((m) => (
              <option key={m.name} value={m.name}>
                {m.display_name}
              </option>
            ))}
          </select>
        </div>

        {/* ── Price Button ── */}
        <button
          type="button"
          onClick={handlePrice}
          disabled={loading}
          className="flex w-full items-center justify-center gap-2 rounded-md bg-indigo-600 px-4 py-2.5 text-sm font-semibold text-white transition-colors hover:bg-indigo-500 disabled:cursor-not-allowed disabled:opacity-50"
        >
          {loading ? (
            <>
              <Loader2 size={16} className="animate-spin" />
              Pricing...
            </>
          ) : (
            <>
              <Calculator size={16} />
              Price
            </>
          )}
        </button>

        {/* ── Booking Section (shown after pricing) ── */}
        {result && !bookingSuccess && (
          <div className="border-t border-slate-700 pt-4">
            <h3 className="mb-3 text-xs font-semibold uppercase tracking-wider text-slate-400">
              Book This Trade
            </h3>

            {/* Direction */}
            <div className="mb-3 flex rounded-md border border-slate-700">
              <button
                type="button"
                onClick={() => setDirection('buy')}
                className={clsx(
                  'flex-1 rounded-l-md px-4 py-2 text-sm font-medium transition-colors',
                  direction === 'buy'
                    ? 'bg-blue-600 text-white'
                    : 'bg-slate-800 text-slate-400 hover:bg-slate-700',
                )}
              >
                Buy
              </button>
              <button
                type="button"
                onClick={() => setDirection('sell')}
                className={clsx(
                  'flex-1 rounded-r-md px-4 py-2 text-sm font-medium transition-colors',
                  direction === 'sell'
                    ? 'bg-orange-600 text-white'
                    : 'bg-slate-800 text-slate-400 hover:bg-slate-700',
                )}
              >
                Sell
              </button>
            </div>

            {/* Quantity + Book */}
            <div className="mb-3 grid grid-cols-2 gap-3">
              <NumericField
                label="Quantity"
                value={quantity}
                onChange={setQuantity}
              />
              <div>
                <label className="mb-1 block text-xs font-medium text-slate-400">
                  Book
                </label>
                <select
                  value={bookId}
                  onChange={(e) => setBookId(e.target.value)}
                  className="w-full rounded-md border border-slate-700 bg-slate-800 px-3 py-2 text-sm text-slate-200 focus:border-indigo-500 focus:outline-none focus:ring-1 focus:ring-indigo-500"
                >
                  {books.map((b) => (
                    <option key={b.book_id} value={b.book_id}>
                      {b.book_name}
                    </option>
                  ))}
                </select>
              </div>
            </div>

            {/* Notional display */}
            <div className="mb-3 rounded-md bg-slate-800/50 px-3 py-2 text-xs text-slate-400">
              Notional: <span className="font-semibold text-slate-200">
                ${fmtNum(result.price * quantity, 2)}
              </span>
            </div>

            {/* Book button */}
            <button
              type="button"
              onClick={handleBook}
              disabled={bookTrade.isPending || !bookId}
              className="flex w-full items-center justify-center gap-2 rounded-md bg-emerald-600 px-4 py-2.5 text-sm font-semibold text-white transition-colors hover:bg-emerald-500 disabled:cursor-not-allowed disabled:opacity-50"
            >
              {bookTrade.isPending ? (
                <>
                  <Loader2 size={16} className="animate-spin" />
                  Booking...
                </>
              ) : (
                <>
                  <CheckCircle size={16} />
                  Book Trade
                </>
              )}
            </button>
          </div>
        )}
      </div>

      {/* ─── Results Panel ─── */}
      <div className="flex-1 rounded-lg border border-slate-800 bg-slate-900 p-6">
        <h2 className="mb-6 text-sm font-semibold text-slate-200">Results</h2>

        {error && (
          <div className="mb-4 rounded-md border border-red-800 bg-red-900/30 px-4 py-3 text-sm text-red-400">
            {error}
          </div>
        )}

        {bookingSuccess && (
          <div className="mb-4 rounded-md border border-emerald-800 bg-emerald-900/30 px-4 py-3">
            <div className="flex items-center justify-between">
              <div className="flex items-center gap-2 text-sm text-emerald-400">
                <CheckCircle size={16} />
                Trade booked successfully
              </div>
              <button
                type="button"
                onClick={() => navigate('/risk')}
                className="flex items-center gap-1 rounded-md bg-emerald-700 px-3 py-1.5 text-xs font-medium text-white hover:bg-emerald-600"
              >
                View in Risk <ArrowRight size={12} />
              </button>
            </div>
            <p className="mt-1 text-xs text-slate-500">
              Trade ID: {bookingSuccess}
            </p>
          </div>
        )}

        {result ? (
          <div className="space-y-6">
            {/* Trade summary */}
            <div className="rounded-lg border border-slate-700 bg-slate-800/50 p-5">
              <div className="flex items-baseline justify-between">
                <div>
                  <p className="text-xs font-medium uppercase tracking-wider text-slate-500">
                    {underlying} {strike.toLocaleString()} {optionType.toUpperCase()}
                  </p>
                  <p className="mt-1 text-3xl font-bold tabular-nums text-slate-100">
                    ${fmtNum(result.price, 2)}
                  </p>
                </div>
                <div className="text-right">
                  <p className="text-xs text-slate-500">Spot: ${spot.toLocaleString()}</p>
                  <p className="text-xs text-slate-500">Vol: {(volatility * 100).toFixed(0)}%</p>
                  <p className="text-xs text-slate-500">Model: {result.model_used}</p>
                </div>
              </div>
            </div>

            {/* Greeks grid */}
            <div className="grid grid-cols-2 gap-4 lg:grid-cols-3">
              <GreekCard label="Delta" value={result.delta} />
              <GreekCard label="Gamma" value={result.gamma} />
              <GreekCard label="Vega" value={result.vega} />
              <GreekCard label="Theta" value={result.theta} />
              <GreekCard label="Rho" value={result.rho} />
            </div>

            {/* Notional impact preview */}
            {result.delta != null && (
              <div className="rounded-lg border border-slate-700 bg-slate-800/30 p-4">
                <p className="mb-2 text-xs font-medium uppercase tracking-wider text-slate-500">
                  Position Impact ({direction.toUpperCase()} {quantity})
                </p>
                <div className="grid grid-cols-3 gap-4 text-sm">
                  <div>
                    <span className="text-slate-500">Delta:</span>{' '}
                    <span className={clsx(
                      'font-semibold tabular-nums',
                      (result.delta ?? 0) * quantity * (direction === 'buy' ? 1 : -1) >= 0
                        ? 'text-emerald-400' : 'text-red-400',
                    )}>
                      {fmtNum((result.delta ?? 0) * quantity * (direction === 'buy' ? 1 : -1))}
                    </span>
                  </div>
                  <div>
                    <span className="text-slate-500">Vega:</span>{' '}
                    <span className="font-semibold tabular-nums text-slate-200">
                      {fmtNum((result.vega ?? 0) * quantity * (direction === 'buy' ? 1 : -1))}
                    </span>
                  </div>
                  <div>
                    <span className="text-slate-500">Theta:</span>{' '}
                    <span className={clsx(
                      'font-semibold tabular-nums',
                      (result.theta ?? 0) * quantity * (direction === 'buy' ? 1 : -1) >= 0
                        ? 'text-emerald-400' : 'text-red-400',
                    )}>
                      {fmtNum((result.theta ?? 0) * quantity * (direction === 'buy' ? 1 : -1))}
                    </span>
                  </div>
                </div>
              </div>
            )}
          </div>
        ) : !error ? (
          <div className="flex h-64 flex-col items-center justify-center text-slate-600">
            <Calculator size={48} className="mb-3" />
            <p className="text-sm">
              Configure parameters and click Price to see results
            </p>
          </div>
        ) : null}
      </div>
    </div>
  );
}

// ── Sub-Components ──

function NumericField({
  label,
  value,
  onChange,
  step = 1,
}: {
  label: string;
  value: number;
  onChange: (v: number) => void;
  step?: number;
}) {
  return (
    <div>
      <label className="mb-1 block text-xs font-medium text-slate-400">
        {label}
      </label>
      <input
        type="number"
        value={value}
        step={step}
        onChange={(e) => onChange(parseFloat(e.target.value) || 0)}
        className="w-full rounded-md border border-slate-700 bg-slate-800 px-3 py-2 text-sm tabular-nums text-slate-200 focus:border-indigo-500 focus:outline-none focus:ring-1 focus:ring-indigo-500"
      />
    </div>
  );
}

function GreekCard({
  label,
  value,
}: {
  label: string;
  value: number | undefined;
}) {
  const v = value ?? 0;
  const isPositive = v >= 0;
  return (
    <div className="rounded-lg border border-slate-700 bg-slate-800/50 p-4">
      <p className="text-xs font-medium uppercase tracking-wider text-slate-500">
        {label}
      </p>
      <p
        className={clsx(
          'mt-1 text-xl font-semibold tabular-nums',
          value == null
            ? 'text-slate-600'
            : isPositive
              ? 'text-emerald-400'
              : 'text-red-400',
        )}
      >
        {fmtNum(value)}
      </p>
    </div>
  );
}
