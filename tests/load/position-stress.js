// Position stress test — concurrent position reads under trade write load.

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
    position_readers: {
      executor: "ramping-vus",
      startVUs: 5,
      stages: [
        { duration: "20s", target: 20 },
        { duration: "1m", target: 40 },
        { duration: "1m", target: 40 },
        { duration: "20s", target: 0 },
      ],
      exec: "readPositions",
    },
    trade_writers: {
      executor: "constant-arrival-rate",
      rate: 20,
      timeUnit: "1s",
      duration: "2m20s",
      preAllocatedVUs: 10,
      maxVUs: 30,
      exec: "writeTrades",
    },
  },
  thresholds: {
    ...standardThresholds,
    "http_req_duration{scenario:position_readers}": ["p(95)<300"],
  },
};

const bookIds = [
  "00000000-0000-0000-0000-000000000001",
  "00000000-0000-0000-0000-000000000002",
];
const instrumentIds = [
  "00000000-0000-0000-0000-000000000001",
  "00000000-0000-0000-0000-000000000002",
  "00000000-0000-0000-0000-000000000003",
];

export function setup() {
  const token = login("trader1", "trader123");
  if (!token) throw new Error("Failed to authenticate");

  const params = authHeaders(token);
  let books = bookIds;

  const bookRes = http.get(`${BASE_URL}/api/v1/books`, params);
  if (bookRes.status === 200) {
    const body = JSON.parse(bookRes.body);
    if (body.books && body.books.length > 0) {
      books = body.books.map((b) => b.id);
    }
  }

  let instruments = instrumentIds;
  const instrRes = http.get(`${BASE_URL}/api/v1/instruments?limit=20`, params);
  if (instrRes.status === 200) {
    const body = JSON.parse(instrRes.body);
    if (body.instruments && body.instruments.length > 0) {
      instruments = body.instruments.map((i) => i.id);
    }
  }

  return { token, books, instruments };
}

export function readPositions(data) {
  const params = authHeaders(data.token);
  const bookId = randomItem(data.books);

  // Read positions for a book.
  const posRes = http.get(
    `${BASE_URL}/api/v1/positions/${bookId}`,
    params
  );
  check(posRes, { "positions 200": (r) => r.status === 200 });

  // Read summary.
  const summaryRes = http.get(
    `${BASE_URL}/api/v1/positions/summary`,
    params
  );
  check(summaryRes, { "summary 200": (r) => r.status === 200 });

  sleep(0.3);
}

export function writeTrades(data) {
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
}
