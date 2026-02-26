// Smoke test — verifies all endpoints are reachable with minimal load.

import http from "k6/http";
import { check, group } from "k6";
import { BASE_URL, login, authHeaders } from "./helpers.js";

export const options = {
  vus: 1,
  iterations: 1,
  thresholds: {
    http_req_failed: ["rate==0"],
  },
};

export function setup() {
  const token = login("admin", "admin123");
  if (!token) throw new Error("Failed to authenticate for smoke test");
  return { token };
}

export default function (data) {
  const params = authHeaders(data.token);

  group("Health", () => {
    const res = http.get(`${BASE_URL}/health`);
    check(res, { "health 200": (r) => r.status === 200 });
  });

  group("Instruments", () => {
    const res = http.get(`${BASE_URL}/api/v1/instruments`, params);
    check(res, { "instruments 200": (r) => r.status === 200 });
  });

  group("Books", () => {
    const res = http.get(`${BASE_URL}/api/v1/books`, params);
    check(res, { "books 200": (r) => r.status === 200 });
  });

  group("Trades", () => {
    const res = http.get(`${BASE_URL}/api/v1/trades`, params);
    check(res, { "trades 200": (r) => r.status === 200 });
  });

  group("Positions", () => {
    const res = http.get(`${BASE_URL}/api/v1/positions`, params);
    check(res, { "positions 200": (r) => r.status === 200 });
  });

  group("Risk Models", () => {
    const res = http.get(`${BASE_URL}/api/v1/risk/models`, params);
    check(res, { "risk models 200": (r) => r.status === 200 });
  });

  group("Recon Status", () => {
    const res = http.get(`${BASE_URL}/api/v1/recon/status`, params);
    check(res, { "recon status 200": (r) => r.status === 200 });
  });

  group("Metrics", () => {
    const res = http.get(`${BASE_URL}/metrics`);
    check(res, { "metrics 200": (r) => r.status === 200 });
  });
}
