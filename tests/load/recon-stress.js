// Recon stress test — trigger reconciliation runs and query breaks concurrently.

import http from "k6/http";
import { check, sleep } from "k6";
import {
  BASE_URL,
  login,
  authHeaders,
  randomItem,
  standardThresholds,
} from "./helpers.js";

export const options = {
  scenarios: {
    recon_triggers: {
      executor: "per-vu-iterations",
      vus: 3,
      iterations: 10,
      exec: "triggerRecon",
    },
    break_readers: {
      executor: "constant-vus",
      vus: 5,
      duration: "2m",
      exec: "readBreaks",
    },
    status_pollers: {
      executor: "constant-vus",
      vus: 3,
      duration: "2m",
      exec: "pollStatus",
    },
  },
  thresholds: {
    ...standardThresholds,
    "http_req_duration{scenario:break_readers}": ["p(95)<500"],
  },
};

const exchanges = ["deribit", "binance", "okx", "bybit"];

export function setup() {
  const token = login("admin", "admin123");
  if (!token) throw new Error("Failed to authenticate");
  return { token };
}

export function triggerRecon(data) {
  const params = authHeaders(data.token);
  const exchange = randomItem(exchanges);

  const res = http.post(
    `${BASE_URL}/api/v1/recon/run`,
    JSON.stringify({ exchange }),
    params
  );
  check(res, {
    "recon triggered": (r) => r.status === 200 || r.status === 202,
  });
  sleep(2);
}

export function readBreaks(data) {
  const params = authHeaders(data.token);

  // List all breaks.
  const breaksRes = http.get(
    `${BASE_URL}/api/v1/recon/breaks`,
    params
  );
  check(breaksRes, { "breaks 200": (r) => r.status === 200 });

  // Filtered by exchange.
  const exchange = randomItem(exchanges);
  const filteredRes = http.get(
    `${BASE_URL}/api/v1/recon/breaks?exchange=${exchange}`,
    params
  );
  check(filteredRes, { "filtered breaks 200": (r) => r.status === 200 });

  sleep(1);
}

export function pollStatus(data) {
  const params = authHeaders(data.token);

  const res = http.get(
    `${BASE_URL}/api/v1/recon/status`,
    params
  );
  check(res, {
    "status 200": (r) => r.status === 200,
  });
  sleep(2);
}
