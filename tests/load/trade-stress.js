// Trade stress test — high-throughput trade creation, listing, and lifecycle.

import http from "k6/http";
import { check, sleep } from "k6";
import {
  BASE_URL,
  login,
  authHeaders,
  generateTrade,
  randomItem,
  standardThresholds,
} from "./helpers.js";

export const options = {
  scenarios: {
    trade_creators: {
      executor: "ramping-vus",
      startVUs: 5,
      stages: [
        { duration: "30s", target: 20 },
        { duration: "1m", target: 50 },
        { duration: "1m", target: 50 },
        { duration: "30s", target: 0 },
      ],
      exec: "createTrades",
    },
    trade_readers: {
      executor: "constant-vus",
      vus: 10,
      duration: "3m",
      exec: "readTrades",
    },
    trade_lifecycle: {
      executor: "per-vu-iterations",
      vus: 5,
      iterations: 20,
      exec: "tradeLifecycle",
    },
  },
  thresholds: {
    ...standardThresholds,
    "http_req_duration{scenario:trade_creators}": ["p(95)<800"],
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

  // Fetch real instruments and books if available.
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

export function createTrades(data) {
  const params = authHeaders(data.token);
  const trade = generateTrade(data.instruments, data.books);

  const res = http.post(
    `${BASE_URL}/api/v1/trades`,
    JSON.stringify(trade),
    params
  );
  check(res, {
    "trade created": (r) => r.status === 200 || r.status === 201,
  });
  sleep(0.1);
}

export function readTrades(data) {
  const params = authHeaders(data.token);

  const listRes = http.get(`${BASE_URL}/api/v1/trades?limit=50`, params);
  check(listRes, { "list trades 200": (r) => r.status === 200 });

  if (listRes.status === 200) {
    const body = JSON.parse(listRes.body);
    if (body.trades && body.trades.length > 0) {
      const trade = randomItem(body.trades);
      const detailRes = http.get(
        `${BASE_URL}/api/v1/trades/${trade.id}`,
        params
      );
      check(detailRes, { "get trade 200": (r) => r.status === 200 });

      const eventsRes = http.get(
        `${BASE_URL}/api/v1/trades/${trade.id}/events`,
        params
      );
      check(eventsRes, { "trade events 200": (r) => r.status === 200 });
    }
  }
  sleep(0.5);
}

export function tradeLifecycle(data) {
  const params = authHeaders(data.token);
  const trade = generateTrade(data.instruments, data.books);

  // Create.
  const createRes = http.post(
    `${BASE_URL}/api/v1/trades`,
    JSON.stringify(trade),
    params
  );
  if (!check(createRes, { "lifecycle: created": (r) => r.status === 200 || r.status === 201 })) {
    return;
  }

  const tradeId = JSON.parse(createRes.body).trade?.id || JSON.parse(createRes.body).id;
  if (!tradeId) return;

  sleep(0.2);

  // Amend.
  const amendPayload = { ...trade, quantity: "999.99", reason: "load test amend" };
  const amendRes = http.put(
    `${BASE_URL}/api/v1/trades/${tradeId}`,
    JSON.stringify(amendPayload),
    params
  );
  check(amendRes, { "lifecycle: amended": (r) => r.status === 200 });

  sleep(0.2);

  // Cancel.
  const cancelRes = http.del(
    `${BASE_URL}/api/v1/trades/${tradeId}`,
    JSON.stringify({ reason: "load test cancel" }),
    params
  );
  check(cancelRes, { "lifecycle: cancelled": (r) => r.status === 200 });

  sleep(0.2);

  // Verify events.
  const eventsRes = http.get(
    `${BASE_URL}/api/v1/trades/${tradeId}/events`,
    params
  );
  check(eventsRes, {
    "lifecycle: events exist": (r) => r.status === 200,
  });
}
