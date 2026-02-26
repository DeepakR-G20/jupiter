export type AssetClass = 'crypto' | 'equity' | 'fx' | 'rates' | 'commodity';
export type InstrumentType = 'spot' | 'future' | 'perpetual' | 'option' | 'swap' | 'forward';
export type OptionType = 'call' | 'put';

export interface Instrument {
  instrument_id: string;
  symbol: string;
  underlying: string;
  asset_class: AssetClass;
  instrument_type: InstrumentType;
  option_type: OptionType | null;
  strike: number | null;
  expiry: string | null;
  exchange: string;
  exchange_symbol: string;
  is_active: boolean;
}
