// Breakpoint test — continuously ramp VUs until the system breaks to find capacity limits.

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
    breakpoint: {
      executor: "ramping-arrival-rate",
      startRate: 10,
      timeUnit: "1s",
      preAllocatedVUs: 50,
      maxVUs: 500,
      stages: [
        { duration: "30s", target: 50 },
        { duration: "30s", target: 100 },
        { duration: "30s", target: 200 },
        { duration: "30s", target: 300 },
        { duration: "30s", target: 500 },
        { duration: "30s", target: 750 },
        { duration: "30s", target: 1000 },
      ],
    },
  },
  thresholds: {
    // Breakpoint test — we WANT to find where it breaks.
    // Set a high bar so the test doesn't abort early.
    http_req_failed: ["rate<0.50"],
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

  if (roll < 0.5) {
    // 50% reads.
    const res = http.get(`${BASE_URL}/api/v1/trades?limit=10`, params);
    check(res, { "bp: read ok": (r) => r.status === 200 });
  } else if (roll < 0.8) {
    // 30% writes.
    const trade = generateTrade(data.instruments, data.books);
    const res = http.post(
      `${BASE_URL}/api/v1/trades`,
      JSON.stringify(trade),
      params
    );
    check(res, { "bp: write ok": (r) => r.status === 200 || r.status === 201 });
  } else {
    // 20% positions.
    const bookId = randomItem(data.books);
    const res = http.get(`${BASE_URL}/api/v1/positions/${bookId}`, params);
    check(res, { "bp: pos ok": (r) => r.status === 200 });
  }
}
