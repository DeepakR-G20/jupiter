import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import {
  Send,
  Loader2,
  MessageSquare,
  Sparkles,
  ArrowRight,
} from 'lucide-react';
import clsx from 'clsx';
import { chatPrice } from '../../api/chat';
import type {
  ChatMessage,
  ParsedTrade,
  PricingResult,
} from '../../types';

// ── Helpers ──

let _counter = 0;
function uid(): string {
  _counter += 1;
  return `msg-${Date.now()}-${_counter}`;
}

function fmtNum(value: number | undefined, decimals = 4): string {
  if (value == null) return '--';
  return value.toLocaleString(undefined, {
    minimumFractionDigits: decimals,
    maximumFractionDigits: decimals,
  });
}

const EXAMPLE_PROMPTS = [
  '6m BTC 68k call in 10 BTC',
  'sell 5 ETH 4000 puts expiring march',
  'BTC perp 2 contracts on deribit',
  'price a 3m 70k BTC straddle',
  'what is the delta on a 60k BTC put?',
];

// ── Sub-Components ──

function ParsedTradeCard({ trade }: { trade: ParsedTrade }) {
  return (
    <div className="mt-2 rounded-md border border-slate-700 bg-slate-800/60 p-3">
      <p className="mb-2 text-xs font-semibold uppercase tracking-wider text-indigo-400">
        Parsed Trade
      </p>
      <div className="grid grid-cols-2 gap-x-4 gap-y-1 text-xs">
        <Detail label="Type" value={trade.instrument_type} />
        <Detail label="Underlying" value={trade.underlying} />
        <Detail label="Direction" value={trade.direction} />
        <Detail label="Quantity" value={String(trade.quantity)} />
        {trade.option_type && (
          <Detail label="Option" value={trade.option_type} />
        )}
        {trade.strike != null && (
          <Detail label="Strike" value={fmtNum(trade.strike, 0)} />
        )}
        {trade.expiry && <Detail label="Expiry" value={trade.expiry} />}
        {trade.exchange && (
          <Detail label="Exchange" value={trade.exchange} />
        )}
      </div>
    </div>
  );
}

function PricingResultCard({ result }: { result: PricingResult }) {
  return (
    <div className="mt-2 rounded-md border border-slate-700 bg-slate-800/60 p-3">
      <p className="mb-2 text-xs font-semibold uppercase tracking-wider text-emerald-400">
        Pricing Result
      </p>
      <div className="mb-2">
        <span className="text-xs text-slate-500">Price: </span>
        <span className="text-lg font-bold tabular-nums text-slate-100">
          ${fmtNum(result.price, 2)}
        </span>
      </div>
      <div className="grid grid-cols-3 gap-x-4 gap-y-1 text-xs">
        {result.delta != null && (
          <GreekPill label="Delta" value={result.delta} />
        )}
        {result.gamma != null && (
          <GreekPill label="Gamma" value={result.gamma} />
        )}
        {result.vega != null && (
          <GreekPill label="Vega" value={result.vega} />
        )}
        {result.theta != null && (
          <GreekPill label="Theta" value={result.theta} />
        )}
        {result.rho != null && (
          <GreekPill label="Rho" value={result.rho} />
        )}
      </div>
      <div className="mt-2 flex gap-4 text-[10px] text-slate-500">
        <span>Model: {result.model_used}</span>
        {result.spot_ref != null && (
          <span>Spot: ${fmtNum(result.spot_ref, 2)}</span>
        )}
        {result.implied_vol != null && (
          <span>IV: {fmtNum(result.implied_vol * 100, 1)}%</span>
        )}
      </div>
    </div>
  );
}

function Detail({ label, value }: { label: string; value: string }) {
  return (
    <div>
      <span className="text-slate-500">{label}: </span>
      <span className="font-medium text-slate-300">{value}</span>
    </div>
  );
}

function GreekPill({ label, value }: { label: string; value: number }) {
  return (
    <div className="flex items-baseline gap-1">
      <span className="text-slate-500">{label}</span>
      <span
        className={clsx(
          'font-mono tabular-nums',
          value >= 0 ? 'text-emerald-400' : 'text-red-400',
        )}
      >
        {fmtNum(value)}
      </span>
    </div>
  );
}

// ── Main Component ──

export default function ChatPricingPanel() {
  const [messages, setMessages] = useState<ChatMessage[]>([]);
  const [input, setInput] = useState('');
  const [loading, setLoading] = useState(false);
  const bottomRef = useRef<HTMLDivElement>(null);
  const inputRef = useRef<HTMLInputElement>(null);

  // Generate session ID on mount
  const sessionId = useMemo(
    () => `session-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
    [],
  );

  // Auto-scroll to bottom
  useEffect(() => {
    bottomRef.current?.scrollIntoView({ behavior: 'smooth' });
  }, [messages]);

  const sendMessage = useCallback(
    async (text: string) => {
      const trimmed = text.trim();
      if (!trimmed || loading) return;

      // Add user message
      const userMsg: ChatMessage = {
        id: uid(),
        role: 'user',
        content: trimmed,
        timestamp: new Date(),
      };
      setMessages((prev) => [...prev, userMsg]);
      setInput('');
      setLoading(true);

      try {
        const response = await chatPrice(trimmed, sessionId);

        const assistantMsg: ChatMessage = {
          id: uid(),
          role: 'assistant',
          content: response.display_message,
          parsed_trade: response.parsed_trade,
          pricing_result: response.pricing_result,
          timestamp: new Date(),
        };

        // If there was an error, still show the message
        if (!response.success && response.error_message) {
          assistantMsg.content =
            response.error_message || 'Something went wrong.';
        }

        setMessages((prev) => [...prev, assistantMsg]);
      } catch (err: unknown) {
        const errMsg =
          err instanceof Error ? err.message : 'Network error';
        const errorAssistant: ChatMessage = {
          id: uid(),
          role: 'assistant',
          content: `Error: ${errMsg}`,
          timestamp: new Date(),
        };
        setMessages((prev) => [...prev, errorAssistant]);
      } finally {
        setLoading(false);
        // Refocus input
        inputRef.current?.focus();
      }
    },
    [loading, sessionId],
  );

  const handleSubmit = useCallback(
    (e: React.FormEvent) => {
      e.preventDefault();
      void sendMessage(input);
    },
    [input, sendMessage],
  );

  const handleExampleClick = useCallback(
    (text: string) => {
      void sendMessage(text);
    },
    [sendMessage],
  );

  const isEmpty = messages.length === 0;

  return (
    <div className="flex h-full flex-col">
      {/* Messages Area */}
      <div className="flex-1 overflow-y-auto px-4 py-6">
        {isEmpty ? (
          /* Empty state */
          <div className="flex h-full flex-col items-center justify-center">
            <div className="mb-6 flex h-16 w-16 items-center justify-center rounded-2xl bg-indigo-600/20">
              <Sparkles size={32} className="text-indigo-400" />
            </div>
            <h2 className="mb-2 text-lg font-semibold text-slate-200">
              Chat Pricing
            </h2>
            <p className="mb-8 max-w-md text-center text-sm text-slate-500">
              Describe a trade in natural language and get instant pricing with
              full Greeks. Try one of the examples below.
            </p>
            <div className="flex flex-wrap justify-center gap-2">
              {EXAMPLE_PROMPTS.map((prompt) => (
                <button
                  key={prompt}
                  type="button"
                  onClick={() => handleExampleClick(prompt)}
                  className="group flex items-center gap-2 rounded-full border border-slate-700 bg-slate-800/50 px-4 py-2 text-sm text-slate-300 transition-colors hover:border-indigo-500/50 hover:bg-slate-800 hover:text-slate-100"
                >
                  {prompt}
                  <ArrowRight
                    size={14}
                    className="text-slate-600 transition-colors group-hover:text-indigo-400"
                  />
                </button>
              ))}
            </div>
          </div>
        ) : (
          /* Message list */
          <div className="mx-auto max-w-3xl space-y-4">
            {messages.map((msg) => (
              <div
                key={msg.id}
                className={clsx(
                  'flex',
                  msg.role === 'user' ? 'justify-end' : 'justify-start',
                )}
              >
                <div
                  className={clsx(
                    'max-w-[85%] rounded-2xl px-4 py-3',
                    msg.role === 'user'
                      ? 'bg-indigo-600 text-white'
                      : 'border border-slate-700 bg-slate-800/60 text-slate-200',
                  )}
                >
                  {/* Avatar line */}
                  <div className="mb-1 flex items-center gap-2">
                    {msg.role === 'assistant' ? (
                      <Sparkles size={12} className="text-indigo-400" />
                    ) : (
                      <MessageSquare size={12} className="text-indigo-200" />
                    )}
                    <span className="text-[10px] uppercase tracking-wider text-slate-400">
                      {msg.role === 'user' ? 'You' : 'Jupiter AI'}
                    </span>
                    <span className="text-[10px] text-slate-600">
                      {msg.timestamp.toLocaleTimeString()}
                    </span>
                  </div>

                  {/* Content */}
                  <p className="whitespace-pre-wrap text-sm leading-relaxed">
                    {msg.content}
                  </p>

                  {/* Parsed Trade Card */}
                  {msg.parsed_trade && (
                    <ParsedTradeCard trade={msg.parsed_trade} />
                  )}

                  {/* Pricing Result Card */}
                  {msg.pricing_result && (
                    <PricingResultCard result={msg.pricing_result} />
                  )}
                </div>
              </div>
            ))}

            {/* Loading indicator */}
            {loading && (
              <div className="flex justify-start">
                <div className="flex items-center gap-2 rounded-2xl border border-slate-700 bg-slate-800/60 px-4 py-3 text-sm text-slate-400">
                  <Loader2 size={14} className="animate-spin" />
                  Thinking...
                </div>
              </div>
            )}

            <div ref={bottomRef} />
          </div>
        )}
      </div>

      {/* Input Area */}
      <div className="border-t border-slate-800 bg-slate-900/80 p-4">
        <form
          onSubmit={handleSubmit}
          className="mx-auto flex max-w-3xl items-center gap-3"
        >
          <input
            ref={inputRef}
            type="text"
            value={input}
            onChange={(e) => setInput(e.target.value)}
            placeholder="Describe a trade to price..."
            disabled={loading}
            className="flex-1 rounded-xl border border-slate-700 bg-slate-800 px-4 py-3 text-sm text-slate-200 placeholder-slate-500 focus:border-indigo-500 focus:outline-none focus:ring-1 focus:ring-indigo-500 disabled:opacity-50"
          />
          <button
            type="submit"
            disabled={loading || !input.trim()}
            className="flex h-11 w-11 shrink-0 items-center justify-center rounded-xl bg-indigo-600 text-white transition-colors hover:bg-indigo-500 disabled:cursor-not-allowed disabled:opacity-50"
          >
            {loading ? (
              <Loader2 size={18} className="animate-spin" />
            ) : (
              <Send size={18} />
            )}
          </button>
        </form>
        <p className="mt-2 text-center text-[10px] text-slate-600">
          Jupiter AI may produce inaccurate results. Always verify pricing
          before trading.
        </p>
      </div>
    </div>
  );
}
