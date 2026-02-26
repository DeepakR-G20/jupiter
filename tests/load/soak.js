// Soak test — sustained moderate load over extended duration to detect memory leaks and degradation.

import http from "k6/http";
import { check, sleep } from "k6";
import {
  BASE_URL,
  login,
  authHeaders,
  generateTrade,
  randomItem,
  randomFloat,
} from "./helpers.js";

export const options = {
  scenarios: {
    mixed_traffic: {
      executor: "constant-arrival-rate",
      rate: 50,
      timeUnit: "1s",
      duration: "30m",
      preAllocatedVUs: 30,
      maxVUs: 60,
      exec: "mixedTraffic",
    },
  },
  thresholds: {
    http_req_duration: ["p(95)<1000", "p(99)<3000"],
    http_req_failed: ["rate<0.02"],
  },
};

const instrumentIds = [
  "00000000-0000-0000-0000-000000000001",
  "00000000-0000-0000-0000-000000000002",
  "00000000-0000-0000-0000-000000000003",
];
const bookIds = [
  "00000000-0000-0000-0000-000000000001",
  "00000000-0000-0000-0000-000000000002",
];

export function setup() {
  const token = login("trader1", "trader123");
  if (!token) throw new Error("Failed to authenticate");

  const params = authHeaders(token);
  let instruments = instrumentIds;
  let books = bookIds;

  const instrRes = http.get(`${BASE_URL}/api/v1/instruments?limit=20`, params);
  if (instrRes.status === 200) {
    const body = JSON.parse(instrRes.body);
    if (body.instruments && body.instruments.length > 0) {
      instruments = body.instruments.map((i) => i.id);
    }
  }

  const bookRes = http.get(`${BASE_URL}/api/v1/books`, params);
  if (bookRes.status === 200) {
    const body = JSON.parse(bookRes.body);
    if (body.books && body.books.length > 0) {
      books = body.books.map((b) => b.id);
    }
  }

  return { token, instruments, books };
}

export function mixedTraffic(data) {
  const params = authHeaders(data.token);

  // Weighted random — simulate realistic traffic mix.
  const roll = Math.random();

  if (roll < 0.3) {
    // 30% — Read trades.
    const res = http.get(`${BASE_URL}/api/v1/trades?limit=20`, params);
    check(res, { "soak: trades 200": (r) => r.status === 200 });
  } else if (roll < 0.45) {
    // 15% — Create trade.
    const trade = generateTrade(data.instruments, data.books);
    const res = http.post(
      `${BASE_URL}/api/v1/trades`,
      JSON.stringify(trade),
      params
    );
    check(res, { "soak: trade created": (r) => r.status === 200 || r.status === 201 });
  } else if (roll < 0.6) {
    // 15% — Read positions.
    const bookId = randomItem(data.books);
    const res = http.get(`${BASE_URL}/api/v1/positions/${bookId}`, params);
    check(res, { "soak: positions 200": (r) => r.status === 200 });
  } else if (roll < 0.75) {
    // 15% — Read Greeks.
    const bookId = randomItem(data.books);
    const res = http.get(`${BASE_URL}/api/v1/risk/greeks/${bookId}`, params);
    check(res, { "soak: greeks 200": (r) => r.status === 200 });
  } else if (roll < 0.85) {
    // 10% — Read instruments.
    const res = http.get(`${BASE_URL}/api/v1/instruments`, params);
    check(res, { "soak: instruments 200": (r) => r.status === 200 });
  } else if (roll < 0.92) {
    // 7% — Read PnL.
    const bookId = randomItem(data.books);
    const res = http.get(`${BASE_URL}/api/v1/risk/pnl/${bookId}`, params);
    check(res, { "soak: pnl 200": (r) => r.status === 200 });
  } else if (roll < 0.97) {
    // 5% — Price request.
    const payload = {
      underlying: randomItem(["BTC", "ETH"]),
      instrument_type: "option",
      option_type: randomItem(["call", "put"]),
      strike: randomFloat(50000, 80000, 0),
      expiry_tenor: randomItem(["1M", "3M", "6M", "12M"]),
      quantity: randomFloat(1, 10, 2),
      model: "black_scholes",
    };
    const res = http.post(
      `${BASE_URL}/api/v1/risk/price`,
      JSON.stringify(payload),
      params
    );
    check(res, { "soak: price 200": (r) => r.status === 200 });
  } else {
    // 3% — Recon status.
    const res = http.get(`${BASE_URL}/api/v1/recon/status`, params);
    check(res, { "soak: recon 200": (r) => r.status === 200 });
  }
}
