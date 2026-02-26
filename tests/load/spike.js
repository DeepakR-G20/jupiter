// Spike test — sudden traffic surge to test auto-scaling and circuit breakers.

import http from "k6/http";
import { check, sleep } from "k6";
import {
  BASE_URL,
  login,
  authHeaders,
  generateTrade,
  randomItem,
} from "./helpers.js";

export const options = {
  scenarios: {
    spike: {
      executor: "ramping-vus",
      startVUs: 5,
      stages: [
        { duration: "10s", target: 5 },    // Warm up.
        { duration: "10s", target: 200 },   // Spike!
        { duration: "30s", target: 200 },   // Sustained spike.
        { duration: "10s", target: 5 },     // Spike drops.
        { duration: "30s", target: 5 },     // Recovery.
        { duration: "10s", target: 200 },   // Second spike.
        { duration: "30s", target: 200 },   // Sustained.
        { duration: "10s", target: 0 },     // Wind down.
      ],
    },
  },
  thresholds: {
    // Relaxed thresholds — we expect some errors during spike.
    http_req_failed: ["rate<0.10"],
    http_req_duration: ["p(95)<5000"],
  },
};

const instrumentIds = [
  "00000000-0000-0000-0000-000000000001",
  "00000000-0000-0000-0000-000000000002",
];
const bookIds = [
  "00000000-0000-0000-0000-000000000001",
];

export function setup() {
  const token = login("trader1", "trader123");
  if (!token) throw new Error("Failed to authenticate");
  return { token, instruments: instrumentIds, books: bookIds };
}

export default function (data) {
  const params = authHeaders(data.token);
  const roll = Math.random();

  if (roll < 0.4) {
    // 40% — list trades (most common read).
    const res = http.get(`${BASE_URL}/api/v1/trades?limit=10`, params);
    check(res, { "spike: trades ok": (r) => r.status === 200 });
  } else if (roll < 0.65) {
    // 25% — create trade.
    const trade = generateTrade(data.instruments, data.books);
    const res = http.post(
      `${BASE_URL}/api/v1/trades`,
      JSON.stringify(trade),
      params
    );
    check(res, { "spike: trade created": (r) => r.status === 200 || r.status === 201 });
  } else if (roll < 0.85) {
    // 20% — positions.
    const bookId = randomItem(data.books);
    const res = http.get(`${BASE_URL}/api/v1/positions/${bookId}`, params);
    check(res, { "spike: positions ok": (r) => r.status === 200 });
  } else {
    // 15% — instruments.
    const res = http.get(`${BASE_URL}/api/v1/instruments`, params);
    check(res, { "spike: instruments ok": (r) => r.status === 200 });
  }

  sleep(0.1);
}
