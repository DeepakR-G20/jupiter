#!/usr/bin/env python3
"""Seed the Jupiter database with instrument reference data."""

import os
import sys
import psycopg2
from datetime import datetime, timezone, timedelta
from uuid import uuid4

DATABASE_URL = os.environ.get(
    "DATABASE_URL",
    "postgres://jupiter:jupiter_dev@localhost:5432/jupiter"
)


def get_btc_option_expiries():
    """Generate quarterly + monthly expiries for BTC options."""
    now = datetime.now(timezone.utc)
    expiries = []
    for months_ahead in [1, 2, 3, 6, 9, 12]:
        exp = now.replace(day=28) + timedelta(days=32 * months_ahead)
        # Last Friday of the month (Deribit standard)
        exp = exp.replace(day=28)
        while exp.weekday() != 4:  # Friday
            exp -= timedelta(days=1)
        exp = exp.replace(hour=8, minute=0, second=0, microsecond=0)
        expiries.append(exp)
    return expiries


def seed_users(cur):
    """Create default admin and trader users."""
    users = [
        ("admin", "admin@jupiter.local", "admin", "$2b$12$LJ3D8vTw1vQz1MKf6X4.aeZ5m5rFVCVj6MnCMmzFU2Q5v5X5Q5X5q"),
        ("trader1", "trader1@jupiter.local", "trader", "$2b$12$LJ3D8vTw1vQz1MKf6X4.aeZ5m5rFVCVj6MnCMmzFU2Q5v5X5Q5X5q"),
        ("trader2", "trader2@jupiter.local", "trader", "$2b$12$LJ3D8vTw1vQz1MKf6X4.aeZ5m5rFVCVj6MnCMmzFU2Q5v5X5Q5X5q"),
        ("risk_mgr", "risk@jupiter.local", "risk_manager", "$2b$12$LJ3D8vTw1vQz1MKf6X4.aeZ5m5rFVCVj6MnCMmzFU2Q5v5X5Q5X5q"),
        ("quant1", "quant1@jupiter.local", "quant", "$2b$12$LJ3D8vTw1vQz1MKf6X4.aeZ5m5rFVCVj6MnCMmzFU2Q5v5X5Q5X5q"),
    ]
    # password_hash above is bcrypt of "password123" — for dev only
    user_ids = {}
    for username, email, role, pw_hash in users:
        uid = str(uuid4())
        cur.execute("""
            INSERT INTO users (user_id, username, email, password_hash, role)
            VALUES (%s, %s, %s, %s, %s)
            ON CONFLICT (username) DO UPDATE SET email = EXCLUDED.email
            RETURNING user_id
        """, (uid, username, email, pw_hash, role))
        user_ids[username] = cur.fetchone()[0]
    return user_ids


def seed_books(cur, user_ids):
    """Create default trading books."""
    books = [
        ("CRYPTO_VOL", "trading", user_ids["trader1"]),
        ("CRYPTO_DELTA", "trading", user_ids["trader1"]),
        ("EQUITY_OPTIONS", "trading", user_ids["trader2"]),
        ("FX_SPOT", "trading", user_ids["trader2"]),
        ("RATES_SWAPS", "trading", user_ids["trader2"]),
        ("HOUSE", "house", user_ids["admin"]),
        ("HEDGE", "hedge", user_ids["admin"]),
    ]
    book_ids = {}
    for name, btype, owner in books:
        bid = str(uuid4())
        cur.execute("""
            INSERT INTO books (book_id, book_name, book_type, owner_id)
            VALUES (%s, %s, %s, %s)
            ON CONFLICT (book_name) DO NOTHING
            RETURNING book_id
        """, (bid, name, btype, owner))
        row = cur.fetchone()
        book_ids[name] = row[0] if row else bid
    return book_ids


def seed_crypto_instruments(cur):
    """Seed BTC and ETH spot, perpetuals, futures, and options."""
    instruments = []

    # BTC Spot
    instruments.append({
        "symbol": "BTC-USD",
        "underlying": "BTC",
        "asset_class": "crypto",
        "instrument_type": "spot",
        "contract_size": 1,
        "settlement_ccy": "USD",
        "quote_ccy": "USD",
        "base_ccy": "BTC",
        "exchange": "deribit",
        "exchange_symbol": "BTC-USD",
        "tick_size": 0.5,
        "lot_size": 0.001,
        "min_order_size": 0.001,
    })

    # ETH Spot
    instruments.append({
        "symbol": "ETH-USD",
        "underlying": "ETH",
        "asset_class": "crypto",
        "instrument_type": "spot",
        "contract_size": 1,
        "settlement_ccy": "USD",
        "quote_ccy": "USD",
        "base_ccy": "ETH",
        "exchange": "deribit",
        "exchange_symbol": "ETH-USD",
        "tick_size": 0.01,
        "lot_size": 0.01,
        "min_order_size": 0.01,
    })

    # BTC Perpetual
    instruments.append({
        "symbol": "BTC-PERPETUAL",
        "underlying": "BTC",
        "asset_class": "crypto",
        "instrument_type": "perpetual",
        "contract_size": 10,
        "settlement_ccy": "USD",
        "quote_ccy": "USD",
        "base_ccy": "BTC",
        "exchange": "deribit",
        "exchange_symbol": "BTC-PERPETUAL",
        "tick_size": 0.5,
        "lot_size": 10,
        "min_order_size": 10,
    })

    # ETH Perpetual
    instruments.append({
        "symbol": "ETH-PERPETUAL",
        "underlying": "ETH",
        "asset_class": "crypto",
        "instrument_type": "perpetual",
        "contract_size": 1,
        "settlement_ccy": "USD",
        "quote_ccy": "USD",
        "base_ccy": "ETH",
        "exchange": "deribit",
        "exchange_symbol": "ETH-PERPETUAL",
        "tick_size": 0.05,
        "lot_size": 1,
        "min_order_size": 1,
    })

    # BTC Options
    expiries = get_btc_option_expiries()
    btc_strikes = [50000, 55000, 60000, 65000, 68000, 70000, 75000, 80000, 85000, 90000, 95000, 100000]

    for expiry in expiries:
        exp_str = expiry.strftime("%d%b%y").upper()
        for strike in btc_strikes:
            for opt_type in ["call", "put"]:
                suffix = "C" if opt_type == "call" else "P"
                symbol = f"BTC-{exp_str}-{strike}-{suffix}"
                instruments.append({
                    "symbol": symbol,
                    "underlying": "BTC",
                    "asset_class": "crypto",
                    "instrument_type": "option",
                    "option_type": opt_type,
                    "strike": strike,
                    "expiry": expiry.isoformat(),
                    "exercise_style": "european",
                    "contract_size": 1,
                    "settlement_ccy": "BTC",
                    "quote_ccy": "BTC",
                    "base_ccy": "BTC",
                    "exchange": "deribit",
                    "exchange_symbol": symbol,
                    "tick_size": 0.0001,
                    "lot_size": 0.1,
                    "min_order_size": 0.1,
                })

    # ETH Options (fewer strikes)
    eth_strikes = [2000, 2500, 3000, 3500, 4000, 4500, 5000]
    for expiry in expiries[:3]:  # Only near-term
        exp_str = expiry.strftime("%d%b%y").upper()
        for strike in eth_strikes:
            for opt_type in ["call", "put"]:
                suffix = "C" if opt_type == "call" else "P"
                symbol = f"ETH-{exp_str}-{strike}-{suffix}"
                instruments.append({
                    "symbol": symbol,
                    "underlying": "ETH",
                    "asset_class": "crypto",
                    "instrument_type": "option",
                    "option_type": opt_type,
                    "strike": strike,
                    "expiry": expiry.isoformat(),
                    "exercise_style": "european",
                    "contract_size": 1,
                    "settlement_ccy": "ETH",
                    "quote_ccy": "ETH",
                    "base_ccy": "ETH",
                    "exchange": "deribit",
                    "exchange_symbol": symbol,
                    "tick_size": 0.0001,
                    "lot_size": 1,
                    "min_order_size": 1,
                })

    return instruments


def seed_equity_instruments(cur):
    """Seed some equity instruments."""
    equities = ["AAPL", "MSFT", "GOOGL", "AMZN", "TSLA", "NVDA", "META"]
    instruments = []
    for ticker in equities:
        instruments.append({
            "symbol": f"{ticker}-USD",
            "underlying": ticker,
            "asset_class": "equity",
            "instrument_type": "spot",
            "contract_size": 1,
            "settlement_ccy": "USD",
            "quote_ccy": "USD",
            "base_ccy": ticker,
            "exchange": "NYSE",
            "exchange_symbol": ticker,
            "tick_size": 0.01,
            "lot_size": 1,
            "min_order_size": 1,
        })
    return instruments


def seed_fx_instruments(cur):
    """Seed FX spot instruments."""
    pairs = [
        ("EURUSD", "EUR", "USD"), ("GBPUSD", "GBP", "USD"),
        ("USDJPY", "USD", "JPY"), ("AUDUSD", "AUD", "USD"),
        ("USDCHF", "USD", "CHF"), ("USDCAD", "USD", "CAD"),
    ]
    instruments = []
    for symbol, base, quote in pairs:
        instruments.append({
            "symbol": symbol,
            "underlying": symbol,
            "asset_class": "fx",
            "instrument_type": "spot",
            "contract_size": 100000,
            "settlement_ccy": quote,
            "quote_ccy": quote,
            "base_ccy": base,
            "exchange": "OTC",
            "exchange_symbol": symbol,
            "tick_size": 0.00001,
            "lot_size": 1000,
            "min_order_size": 1000,
        })
    return instruments


def insert_instruments(cur, instruments):
    """Insert instruments into the database."""
    count = 0
    for inst in instruments:
        cur.execute("""
            INSERT INTO instruments (
                instrument_id, symbol, underlying, asset_class, instrument_type,
                option_type, strike, expiry, exercise_style,
                contract_size, settlement_ccy, quote_ccy, base_ccy,
                exchange, exchange_symbol, tick_size, lot_size, min_order_size
            ) VALUES (
                %s, %s, %s, %s, %s,
                %s, %s, %s, %s,
                %s, %s, %s, %s,
                %s, %s, %s, %s, %s
            ) ON CONFLICT (symbol) DO NOTHING
        """, (
            str(uuid4()),
            inst["symbol"], inst["underlying"], inst["asset_class"], inst["instrument_type"],
            inst.get("option_type"), inst.get("strike"), inst.get("expiry"), inst.get("exercise_style"),
            inst["contract_size"], inst["settlement_ccy"], inst["quote_ccy"], inst["base_ccy"],
            inst.get("exchange"), inst.get("exchange_symbol"),
            inst.get("tick_size"), inst.get("lot_size"), inst.get("min_order_size"),
        ))
        count += 1
    return count


def main():
    print(f"Connecting to: {DATABASE_URL}")
    conn = psycopg2.connect(DATABASE_URL)
    conn.autocommit = False

    try:
        cur = conn.cursor()

        print("Seeding users...")
        user_ids = seed_users(cur)
        print(f"  Created {len(user_ids)} users")

        print("Seeding books...")
        book_ids = seed_books(cur, user_ids)
        print(f"  Created {len(book_ids)} books")

        print("Seeding crypto instruments...")
        crypto = seed_crypto_instruments(cur)
        count = insert_instruments(cur, crypto)
        print(f"  Created {count} crypto instruments")

        print("Seeding equity instruments...")
        equity = seed_equity_instruments(cur)
        count = insert_instruments(cur, equity)
        print(f"  Created {count} equity instruments")

        print("Seeding FX instruments...")
        fx = seed_fx_instruments(cur)
        count = insert_instruments(cur, fx)
        print(f"  Created {count} FX instruments")

        conn.commit()
        print("\nSeed complete!")

    except Exception as e:
        conn.rollback()
        print(f"Error: {e}", file=sys.stderr)
        sys.exit(1)
    finally:
        conn.close()


if __name__ == "__main__":
    main()
