import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import clsx from 'clsx';
import { Send } from 'lucide-react';
import { createTrade } from '../../api/trades';
import { getBooks } from '../../api/books';
import { getInstruments } from '../../api/instruments';
import type { CreateTradeRequest, Direction } from '../../types';

const INITIAL_FORM: CreateTradeRequest = {
  book_id: '',
  instrument_id: '',
  direction: 'buy',
  quantity: 0,
  price: 0,
  counterparty: '',
  venue: '',
  strategy_tag: '',
  notes: '',
};

export default function TradeTicket() {
  const queryClient = useQueryClient();
  const [form, setForm] = useState<CreateTradeRequest>({ ...INITIAL_FORM });
  const [instrumentSearch, setInstrumentSearch] = useState('');

  const { data: books = [] } = useQuery({
    queryKey: ['books'],
    queryFn: getBooks,
  });

  const { data: instruments = [] } = useQuery({
    queryKey: ['instruments', instrumentSearch],
    queryFn: () => getInstruments({ search: instrumentSearch || undefined }),
    enabled: true,
  });

  const mutation = useMutation({
    mutationFn: createTrade,
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['trades'] });
      setForm({ ...INITIAL_FORM });
      setInstrumentSearch('');
    },
  });

  const setField = <K extends keyof CreateTradeRequest>(
    field: K,
    value: CreateTradeRequest[K],
  ) => {
    setForm((prev) => ({ ...prev, [field]: value }));
  };

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    if (!form.book_id || !form.instrument_id || form.quantity <= 0 || form.price <= 0) {
      return;
    }
    mutation.mutate(form);
  };

  return (
    <form
      onSubmit={handleSubmit}
      className="rounded-lg border border-slate-800 bg-slate-900 p-5"
    >
      <h3 className="mb-4 text-base font-semibold text-slate-100">
        New Trade
      </h3>

      <div className="grid grid-cols-2 gap-4">
        {/* Book */}
        <div>
          <label className="mb-1 block text-xs font-medium text-slate-400">
            Book
          </label>
          <select
            value={form.book_id}
            onChange={(e) => setField('book_id', e.target.value)}
            className="w-full rounded-md border border-slate-700 bg-slate-800 px-3 py-2 text-sm text-slate-200 outline-none focus:border-indigo-500 focus:ring-1 focus:ring-indigo-500"
          >
            <option value="">Select book...</option>
            {books.map((b) => (
              <option key={b.book_id} value={b.book_id}>
                {b.book_name}
              </option>
            ))}
          </select>
        </div>

        {/* Instrument */}
        <div>
          <label className="mb-1 block text-xs font-medium text-slate-400">
            Instrument
          </label>
          <select
            value={form.instrument_id}
            onChange={(e) => setField('instrument_id', e.target.value)}
            className="w-full rounded-md border border-slate-700 bg-slate-800 px-3 py-2 text-sm text-slate-200 outline-none focus:border-indigo-500 focus:ring-1 focus:ring-indigo-500"
          >
            <option value="">Select instrument...</option>
            {instruments.map((inst) => (
              <option key={inst.instrument_id} value={inst.instrument_id}>
                {inst.symbol} ({inst.exchange})
              </option>
            ))}
          </select>
        </div>

        {/* Direction */}
        <div className="col-span-2">
          <label className="mb-1 block text-xs font-medium text-slate-400">
            Direction
          </label>
          <div className="flex gap-2">
            {(['buy', 'sell'] as Direction[]).map((dir) => (
              <button
                key={dir}
                type="button"
                onClick={() => setField('direction', dir)}
                className={clsx(
                  'flex-1 rounded-md py-2 text-sm font-semibold transition-colors',
                  form.direction === dir
                    ? dir === 'buy'
                      ? 'bg-blue-600 text-white'
                      : 'bg-orange-600 text-white'
                    : 'border border-slate-700 bg-slate-800 text-slate-400 hover:bg-slate-750',
                )}
              >
                {dir.toUpperCase()}
              </button>
            ))}
          </div>
        </div>

        {/* Quantity */}
        <div>
          <label className="mb-1 block text-xs font-medium text-slate-400">
            Quantity
          </label>
          <input
            type="number"
            step="any"
            min="0"
            value={form.quantity || ''}
            onChange={(e) => setField('quantity', parseFloat(e.target.value) || 0)}
            placeholder="0.00"
            className="w-full rounded-md border border-slate-700 bg-slate-800 px-3 py-2 text-sm text-slate-200 outline-none focus:border-indigo-500 focus:ring-1 focus:ring-indigo-500"
          />
        </div>

        {/* Price */}
        <div>
          <label className="mb-1 block text-xs font-medium text-slate-400">
            Price
          </label>
          <input
            type="number"
            step="any"
            min="0"
            value={form.price || ''}
            onChange={(e) => setField('price', parseFloat(e.target.value) || 0)}
            placeholder="0.00"
            className="w-full rounded-md border border-slate-700 bg-slate-800 px-3 py-2 text-sm text-slate-200 outline-none focus:border-indigo-500 focus:ring-1 focus:ring-indigo-500"
          />
        </div>

        {/* Counterparty */}
        <div>
          <label className="mb-1 block text-xs font-medium text-slate-400">
            Counterparty
          </label>
          <input
            type="text"
            value={form.counterparty}
            onChange={(e) => setField('counterparty', e.target.value)}
            placeholder="e.g. Citadel"
            className="w-full rounded-md border border-slate-700 bg-slate-800 px-3 py-2 text-sm text-slate-200 outline-none focus:border-indigo-500 focus:ring-1 focus:ring-indigo-500"
          />
        </div>

        {/* Venue */}
        <div>
          <label className="mb-1 block text-xs font-medium text-slate-400">
            Venue
          </label>
          <input
            type="text"
            value={form.venue}
            onChange={(e) => setField('venue', e.target.value)}
            placeholder="e.g. Binance"
            className="w-full rounded-md border border-slate-700 bg-slate-800 px-3 py-2 text-sm text-slate-200 outline-none focus:border-indigo-500 focus:ring-1 focus:ring-indigo-500"
          />
        </div>

        {/* Strategy Tag */}
        <div>
          <label className="mb-1 block text-xs font-medium text-slate-400">
            Strategy Tag
          </label>
          <input
            type="text"
            value={form.strategy_tag || ''}
            onChange={(e) => setField('strategy_tag', e.target.value)}
            placeholder="e.g. momentum"
            className="w-full rounded-md border border-slate-700 bg-slate-800 px-3 py-2 text-sm text-slate-200 outline-none focus:border-indigo-500 focus:ring-1 focus:ring-indigo-500"
          />
        </div>

        {/* Notes */}
        <div>
          <label className="mb-1 block text-xs font-medium text-slate-400">
            Notes
          </label>
          <input
            type="text"
            value={form.notes || ''}
            onChange={(e) => setField('notes', e.target.value)}
            placeholder="Optional notes"
            className="w-full rounded-md border border-slate-700 bg-slate-800 px-3 py-2 text-sm text-slate-200 outline-none focus:border-indigo-500 focus:ring-1 focus:ring-indigo-500"
          />
        </div>
      </div>

      {/* Notional preview */}
      {form.quantity > 0 && form.price > 0 && (
        <div className="mt-4 rounded-md bg-slate-800 p-3">
          <span className="text-xs text-slate-400">Notional: </span>
          <span className="text-sm font-semibold text-slate-200">
            {(form.quantity * form.price).toLocaleString(undefined, {
              minimumFractionDigits: 2,
              maximumFractionDigits: 2,
            })}
          </span>
        </div>
      )}

      {/* Error */}
      {mutation.isError && (
        <div className="mt-3 rounded-md bg-red-900/30 px-3 py-2 text-sm text-red-400">
          Failed to create trade. Please try again.
        </div>
      )}

      {/* Success */}
      {mutation.isSuccess && (
        <div className="mt-3 rounded-md bg-green-900/30 px-3 py-2 text-sm text-green-400">
          Trade created successfully.
        </div>
      )}

      {/* Submit */}
      <button
        type="submit"
        disabled={
          mutation.isPending ||
          !form.book_id ||
          !form.instrument_id ||
          form.quantity <= 0 ||
          form.price <= 0
        }
        className={clsx(
          'mt-4 flex w-full items-center justify-center gap-2 rounded-md py-2.5 text-sm font-semibold transition-colors',
          'bg-indigo-600 text-white hover:bg-indigo-500',
          'disabled:cursor-not-allowed disabled:opacity-50',
        )}
      >
        <Send size={16} />
        {mutation.isPending ? 'Submitting...' : 'Submit Trade'}
      </button>
    </form>
  );
}
